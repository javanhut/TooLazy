//! Streaming a display. Always having the newest frame, and knowing when the screen last
//! changed, replaces a slow "act, sleep, screenshot" cycle.
use crate::{now, put, Passed};
use block2::RcBlock;
use dispatch2::{DispatchQueue, DispatchRetained};
use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::{AnyObject, ProtocolObject};
use objc2::{define_class, msg_send, AnyThread};
use objc2_app_kit::{NSRunningApplication, NSWorkspace};
use objc2_core_foundation::{CFRetained, CFString, CGRect};
use objc2_core_media::{CMSampleBuffer, CMTime};
use objc2_core_video::{
    kCVPixelFormatType_32BGRA, CVPixelBuffer, CVPixelBufferGetBaseAddress, CVPixelBufferGetBytesPerRow, CVPixelBufferGetHeight,
    CVPixelBufferGetWidth, CVPixelBufferLockBaseAddress, CVPixelBufferLockFlags, CVPixelBufferUnlockBaseAddress,
};
use objc2_foundation::{NSArray, NSDictionary, NSError, NSNumber, NSObject, NSObjectProtocol, NSString};
use objc2_screen_capture_kit::{
    SCContentFilter, SCFrameStatus, SCRunningApplication, SCShareableContent, SCStream, SCStreamConfiguration, SCStreamDelegate,
    SCStreamFrameInfoDirtyRects, SCStreamFrameInfoStatus, SCStreamOutput, SCStreamOutputType,
};
use std::ffi::c_char;
use std::sync::{mpsc, Mutex, OnceLock};
use std::time::Duration;

/// A blinking text cursor, in square points, shouldn't look like the app is still busy.
const DIRTY_AREA: f64 = 400.;
const PATIENCE: Duration = Duration::from_secs(10);
const MENU_BAR: &str = "toolazy.menubar";

extern "C" {
    fn CGRectMakeWithDictionaryRepresentation(from: *const AnyObject, rect: *mut CGRect) -> bool;
    static kCGColorSpaceSRGB: &'static CFString;
}

struct Capture {
    stream: Option<(Retained<SCStream>, Retained<Output>)>,
    frame: Option<CFRetained<CVPixelBuffer>>,
    changed: f64,
    /// What the current stream shows: the display, and the size of the picture.
    shows: (u32, i32, i32),
    policy: Policy,
}
static CAPTURE: Mutex<Passed<Capture>> =
    Mutex::new(Passed(Capture { stream: None, frame: None, changed: 0., shows: (0, 0, 0), policy: Policy::Restricted }));

impl Capture {
    fn is(&self, stream: &SCStream) -> bool {
        self.stream.as_ref().is_some_and(|(current, _)| std::ptr::eq(&**current, stream))
    }
}

define_class!(
    #[unsafe(super(NSObject))]
    #[name = "TooLazyCapture"]
    struct Output;

    unsafe impl NSObjectProtocol for Output {}

    unsafe impl SCStreamOutput for Output {
        #[unsafe(method(stream:didOutputSampleBuffer:ofType:))]
        fn output(&self, stream: &SCStream, sample: &CMSampleBuffer, kind: SCStreamOutputType) {
            if kind == SCStreamOutputType::Screen {
                unsafe { took(stream, sample) };
            }
        }
    }

    unsafe impl SCStreamDelegate for Output {
        #[unsafe(method(stream:didStopWithError:))]
        fn stopped(&self, stream: &SCStream, error: &NSError) {
            eprintln!("Screen capture stopped: {}", error.localizedDescription());
            forget(stream);
        }
    }
);

unsafe fn took(stream: &SCStream, sample: &CMSampleBuffer) {
    let Some(attachments) = sample.sample_attachments_array(false) else { return };
    // An array of dictionaries, which Foundation's own types can read.
    let attachments = &*(&*attachments as *const _ as *const NSArray<NSDictionary<NSString, AnyObject>>);
    let Some(info) = attachments.firstObject() else { return };
    let status = info.objectForKey(SCStreamFrameInfoStatus).and_then(|status| status.downcast::<NSNumber>().ok());
    if status.is_none_or(|status| status.integerValue() != SCFrameStatus::Complete.0) {
        return;
    }
    let Some(image) = sample.image_buffer() else { return };

    let area = match info.objectForKey(SCStreamFrameInfoDirtyRects).and_then(|dirty| dirty.downcast::<NSArray>().ok()) {
        None => f64::INFINITY,
        Some(dirty) => dirty
            .iter()
            .map(|item| {
                let mut rect = CGRect::default();
                let read = CGRectMakeWithDictionaryRepresentation(&*item, &mut rect);
                if read {
                    rect.size.width * rect.size.height
                } else {
                    0.
                }
            })
            .sum(),
    };

    let mut capture = CAPTURE.lock().unwrap();
    if !capture.0.is(stream) {
        return; // a last frame from a stream that was replaced
    }
    let old = capture.0.frame.replace(image);
    if area > DIRTY_AREA {
        capture.0.changed = now();
    }
    drop(capture);
    drop(old);
}

/// Forgets the stream after it stops, so the next use starts a new one.
fn forget(stopped: &SCStream) {
    let mut capture = CAPTURE.lock().unwrap();
    if !capture.0.is(stopped) {
        return;
    }
    let (stream, frame) = (capture.0.stream.take(), capture.0.frame.take());
    drop(capture);
    drop(frame);
    // Not now: this can run inside the stream's own callback.
    if let Some((stream, output)) = stream {
        let _ = Retained::autorelease_ptr(stream);
        let _ = Retained::autorelease_ptr(output);
    }
}

fn reason(problem: Option<Retained<NSError>>) -> String {
    problem.map_or("unknown reason".into(), |problem| problem.localizedDescription().to_string())
}

/// A handler that passes on the error it's called with. macOS calls it on a thread of its
/// own, so waiting is safe as long as the main thread never does.
type Handler = RcBlock<dyn Fn(*mut NSError)>;
fn handler() -> (Handler, mpsc::Receiver<Passed<Option<Retained<NSError>>>>) {
    let (send, wait) = mpsc::channel();
    let handler = RcBlock::new(move |problem: *mut NSError| {
        let _ = send.send(Passed(unsafe { Retained::retain(problem) }));
    });
    (handler, wait)
}

/// Whether a process is ours: this one, or a window host it started.
fn ours(pid: i32) -> bool {
    let own = std::process::id();
    if pid as u32 == own {
        return true;
    }
    let mut info = std::mem::MaybeUninit::<libc::proc_bsdinfo>::zeroed();
    let size = std::mem::size_of::<libc::proc_bsdinfo>() as i32;
    let read = unsafe { libc::proc_pidinfo(pid, libc::PROC_PIDTBSDINFO, 0, info.as_mut_ptr().cast(), size) };
    read == size && unsafe { info.assume_init() }.pbi_ppid == own
}

#[derive(Clone, PartialEq)]
enum Policy {
    // Only apps selected by the user.
    Restricted,
    // Exclude these menu bar processes and reject frames if a new one launches.
    Exclude(Vec<i32>),
    // The menu bar has no shareable windows. Only include verified apps.
    Include(Vec<i32>),
}

fn can_exclude(running: &[i32], listed: &[i32]) -> bool {
    running.iter().all(|pid| listed.contains(pid))
}

impl Policy {
    fn exposed(&self) -> bool {
        let Self::Exclude(without) = self else { return false };
        let running = NSRunningApplication::runningApplicationsWithBundleIdentifier(&NSString::from_str(MENU_BAR));
        running.iter().any(|app| !without.contains(&app.processIdentifier()))
    }

    fn reusable(&self) -> bool {
        // Rebuild a positive filter when a newly launched app comes forward.
        if let Self::Include(known) = self {
            let front = NSWorkspace::sharedWorkspace().frontmostApplication();
            return front.is_none_or(|app| known.contains(&app.processIdentifier()));
        }
        !self.exposed()
    }
}

unsafe fn filter(display: u32, pids: Option<&[i32]>) -> Result<(Retained<SCContentFilter>, Policy), String> {
    let (send, wait) = mpsc::channel();
    let done = RcBlock::new(move |content: *mut SCShareableContent, problem: *mut NSError| {
        let _ = send.send(Passed((Retained::retain(content), Retained::retain(problem))));
    });
    SCShareableContent::getShareableContentExcludingDesktopWindows_onScreenWindowsOnly_completionHandler(false, false, &done);
    let Ok(Passed((content, problem))) = wait.recv_timeout(PATIENCE) else {
        return Err("macOS took too long to answer".into());
    };
    let content = content.ok_or_else(|| reason(problem))?;
    let shown = content.displays().iter().find(|candidate| candidate.displayID() == display);
    let shown = shown.ok_or("that display isn't available for capture")?;

    // A status-only app may be running without a single shareable window.
    // ScreenCaptureKit then omits it from applications(), so it cannot be
    // explicitly excluded. In that case include only known safe applications.
    // A pairing window opened later stays outside this list.
    let running: Vec<i32> = NSRunningApplication::runningApplicationsWithBundleIdentifier(&NSString::from_str(MENU_BAR))
        .iter().map(|app| app.processIdentifier()).collect();
    let menu_bar = |app: &SCRunningApplication| running.contains(&app.processID()) || app.bundleIdentifier().to_string() == MENU_BAR;
    let apps = content.applications();
    let listed: Vec<i32> = apps.iter().filter(|app| menu_bar(app)).map(|app| app.processID()).collect();
    let exclude = pids.is_none() && can_exclude(&running, &listed);
    let chosen: Vec<_> = apps.iter().filter(|app| {
        let pid = app.processID();
        if let Some(pids) = pids {
            return pids.contains(&pid) && !menu_bar(app);
        }
        (ours(pid) || menu_bar(app)) == exclude
    }).collect();
    if !exclude && chosen.is_empty() {
        return Err("No eligible applications to capture".into());
    }
    let policy = if exclude {
        Policy::Exclude(listed)
    } else if pids.is_some() {
        Policy::Restricted
    } else {
        Policy::Include(chosen.iter().map(|app| app.processID()).collect())
    };
    let (chosen, none) = (NSArray::from_retained_slice(&chosen), NSArray::new());
    let filter = SCContentFilter::alloc();
    let filter = if exclude {
        SCContentFilter::initWithDisplay_excludingApplications_exceptingWindows(filter, &shown, &chosen, &none)
    } else {
        SCContentFilter::initWithDisplay_includingApplications_exceptingWindows(filter, &shown, &chosen, &none)
    };
    Ok((filter, policy))
}

unsafe fn start(display: u32, pids: Option<&[i32]>, width: i32, height: i32) -> Result<(), String> {
    let (filter, policy) = filter(display, pids)?;
    let how = SCStreamConfiguration::new();
    how.setWidth(width as usize);
    how.setHeight(height as usize);
    how.setMinimumFrameInterval(CMTime::new(1, 30));
    how.setQueueDepth(5);
    // Otherwise moving the mouse counts as a screen change.
    how.setShowsCursor(false);
    how.setPixelFormat(kCVPixelFormatType_32BGRA);
    // The JPEG carries no color profile, so it has to be sRGB.
    how.setColorSpaceName(kCGColorSpaceSRGB);

    let output: Retained<Output> = msg_send![Output::alloc(), init];
    let stream =
        SCStream::initWithFilter_configuration_delegate(SCStream::alloc(), &filter, &how, Some(ProtocolObject::from_ref(&*output)));
    static QUEUE: OnceLock<DispatchRetained<DispatchQueue>> = OnceLock::new();
    let queue = QUEUE.get_or_init(|| DispatchQueue::new("toolazy.screen", None));
    stream
        .addStreamOutput_type_sampleHandlerQueue_error(ProtocolObject::from_ref(&*output), SCStreamOutputType::Screen, Some(queue))
        .map_err(|problem| reason(Some(problem)))?;

    // Before it starts, so its first frame is recognized as current.
    {
        let mut capture = CAPTURE.lock().unwrap();
        capture.0.stream = Some((stream.clone(), output));
        capture.0.shows = (display, width, height);
        capture.0.policy = policy;
    }
    let (started, wait) = handler();
    stream.startCaptureWithCompletionHandler(Some(&started));
    match wait.recv_timeout(PATIENCE) {
        Err(_) => {
            forget(&stream);
            stream.stopCaptureWithCompletionHandler(None);
            return Err("macOS took too long to start it".into());
        }
        Ok(Passed(Some(problem))) => {
            forget(&stream);
            return Err(reason(Some(problem)));
        }
        Ok(Passed(None)) => {}
    }
    // Wait for the first frame so the caller never sees an empty screen.
    for _ in 0..200 {
        if CAPTURE.lock().unwrap().0.frame.is_some() {
            break;
        }
        std::thread::sleep(Duration::from_millis(10));
    }
    Ok(())
}

fn current() -> Option<(Retained<SCStream>, (u32, i32, i32))> {
    let capture = CAPTURE.lock().unwrap();
    capture.0.stream.as_ref().map(|(stream, _)| (stream.clone(), capture.0.shows))
}

unsafe fn chosen<'a>(pids: *const i32, count: i32) -> Option<&'a [i32]> {
    match count {
        ..0 => None,
        0 => Some(&[]),
        _ => Some(std::slice::from_raw_parts(pids, count as usize)),
    }
}

unsafe fn told(result: Result<(), String>, error: *mut c_char, capacity: i32) -> i32 {
    match result {
        Ok(()) => 1,
        Err(reason) => {
            put(error, capacity.max(0) as usize, &reason);
            0
        }
    }
}

/// Starts streaming a display into a width x height image, unless that is already
/// running; a different display or size, or a menu bar app that started since, replaces
/// the current stream. pids limits it to
/// those apps, so none means an empty picture; a count of -1 captures everything but our
/// own windows and those of our window hosts. 1 on success, else error says why.
#[no_mangle]
pub unsafe extern "C" fn tl_screen_start(
    display: u32,
    pids: *const i32,
    count: i32,
    width: i32,
    height: i32,
    error: *mut c_char,
    capacity: i32,
) -> i32 {
    autoreleasepool(|_| {
        if let Some((_, shows)) = current() {
            let policy = CAPTURE.lock().unwrap().0.policy.clone();
            if shows == (display, width, height) && policy.reusable() {
                return 1;
            }
            tl_screen_stop();
        }
        told(start(display, chosen(pids, count), width, height), error, capacity)
    })
}

/// Reads the running apps again, needed after one launches while capturing, or a window
/// host does. 1 on success.
#[no_mangle]
pub unsafe extern "C" fn tl_screen_refresh(pids: *const i32, count: i32, error: *mut c_char, capacity: i32) -> i32 {
    autoreleasepool(|_| {
        let Some((stream, (display, width, height))) = current() else {
            return 1; // the next start reads the apps anyway
        };
        let update = || {
            let (filter, policy) = filter(display, chosen(pids, count))?;
            let known = CAPTURE.lock().unwrap().0.policy.clone();
            if policy != known {
                // The newest frame may show it, and a still screen wouldn't bring another.
                tl_screen_stop();
                return start(display, chosen(pids, count), width, height);
            }
            let (updated, wait) = handler();
            stream.updateContentFilter_completionHandler(&filter, Some(&updated));
            match wait.recv_timeout(PATIENCE) {
                Err(_) => Err("macOS took too long to update it".into()),
                Ok(Passed(Some(problem))) => Err(reason(Some(problem))),
                Ok(Passed(None)) => Ok(()),
            }
        };
        told(update(), error, capacity)
    })
}

/// Stops streaming and drops the newest frame, so nothing captured so far is used again.
#[no_mangle]
pub unsafe extern "C" fn tl_screen_stop() {
    autoreleasepool(|_| {
        if let Some((stream, _)) = current() {
            forget(&stream);
            stream.stopCaptureWithCompletionHandler(None);
        }
    })
}

/// Copies the newest frame into dst as tightly packed RGBA. 1 on success, 0 if there is
/// none of that size, or if it may show a menu bar app until the next tl_screen_start.
#[no_mangle]
pub unsafe extern "C" fn tl_screen_copy(dst: *mut u8, width: i32, height: i32) -> i32 {
    if dst.is_null() || width <= 0 || height <= 0 {
        return 0;
    }
    let (frame, policy) = {
        let capture = CAPTURE.lock().unwrap();
        (capture.0.frame.clone(), capture.0.policy.clone())
    };
    let Some(frame) = frame else { return 0 };
    // After taking the frame, so an app that was running by then is noticed.
    if autoreleasepool(|_| policy.exposed()) {
        return 0;
    }
    let (width, height) = (width as usize, height as usize);
    if CVPixelBufferGetWidth(&frame) != width || CVPixelBufferGetHeight(&frame) != height {
        return 0;
    }
    if CVPixelBufferLockBaseAddress(&frame, CVPixelBufferLockFlags::ReadOnly) != 0 {
        return 0;
    }
    let base = CVPixelBufferGetBaseAddress(&frame) as *const u8;
    if !base.is_null() {
        let stride = CVPixelBufferGetBytesPerRow(&frame);
        for row in 0..height {
            let from = std::slice::from_raw_parts(base.add(row * stride), width * 4);
            let to = std::slice::from_raw_parts_mut(dst.add(row * width * 4), width * 4);
            for (to, from) in to.as_chunks_mut::<4>().0.iter_mut().zip(from.as_chunks::<4>().0) {
                *to = [from[2], from[1], from[0], 255];
            }
        }
    }
    CVPixelBufferUnlockBaseAddress(&frame, CVPixelBufferLockFlags::ReadOnly);
    !base.is_null() as i32
}

/// When the screen last changed, as seconds since 1970; 0 if it never has.
#[no_mangle]
pub extern "C" fn tl_screen_last_change() -> f64 {
    CAPTURE.lock().unwrap().0.changed
}

#[cfg(test)]
mod tests {
    use super::can_exclude;

    #[test]
    fn status_only_menu_requires_positive_filter() {
        assert!(can_exclude(&[], &[]));
        assert!(can_exclude(&[42], &[42]));
        assert!(!can_exclude(&[42], &[]));
        assert!(!can_exclude(&[42, 43], &[42]));
    }
}
