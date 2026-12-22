//! Streaming a display. Always having the newest frame, and knowing when the screen last
//! changed, replaces a slow "act, sleep, screenshot" cycle.
use crate::{now, put, Passed};
use block2::RcBlock;
use dispatch2::{DispatchQueue, DispatchRetained};
use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::{AnyObject, ProtocolObject};
use objc2::{define_class, msg_send, AnyThread};
use objc2_app_kit::NSRunningApplication;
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
    /// The menu bar apps it leaves out, or None if it only shows chosen apps.
    without: Option<Vec<i32>>,
}
static CAPTURE: Mutex<Passed<Capture>> =
    Mutex::new(Passed(Capture { stream: None, frame: None, changed: 0., shows: (0, 0, 0), without: None }));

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

/// Whether a menu bar app is running that a capture without these doesn't leave out,
/// because it started later. Its pairing code could then be in the picture.
fn exposed(without: &Option<Vec<i32>>) -> bool {
    let Some(without) = without else { return false };
    let running = NSRunningApplication::runningApplicationsWithBundleIdentifier(&NSString::from_str(MENU_BAR));
    running.iter().any(|app| !without.contains(&app.processIdentifier()))
}

/// Shows a display, limited to the apps with these pids. None is everything but us
/// and our window hosts. The menu bar app is never shown: it may have a pairing code open.
/// Also returns what goes in [`Capture::without`].
unsafe fn filter(display: u32, pids: Option<&[i32]>) -> Result<(Retained<SCContentFilter>, Option<Vec<i32>>), String> {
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

    let menu_bar = |app: &SCRunningApplication| unsafe { app.bundleIdentifier() }.to_string() == MENU_BAR;
    let wanted = |app: &SCRunningApplication| match pids {
        None => ours(app.processID()) || menu_bar(app),
        Some(pids) => pids.contains(&app.processID()) && !menu_bar(app),
    };
    let chosen: Vec<Retained<SCRunningApplication>> = content.applications().iter().filter(|app| wanted(app)).collect();
    let without = pids.is_none().then(|| chosen.iter().filter(|app| menu_bar(app)).map(|app| app.processID()).collect());
    let (chosen, none) = (NSArray::from_retained_slice(&chosen), NSArray::new());
    let filter = SCContentFilter::alloc();
    let filter = match pids {
        None => SCContentFilter::initWithDisplay_excludingApplications_exceptingWindows(filter, &shown, &chosen, &none),
        Some(_) => SCContentFilter::initWithDisplay_includingApplications_exceptingWindows(filter, &shown, &chosen, &none),
    };
    Ok((filter, without))
}

unsafe fn start(display: u32, pids: Option<&[i32]>, width: i32, height: i32) -> Result<(), String> {
    let (filter, without) = filter(display, pids)?;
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
        capture.0.without = without;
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
            let without = CAPTURE.lock().unwrap().0.without.clone();
            if shows == (display, width, height) && !exposed(&without) {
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
            let (filter, without) = filter(display, chosen(pids, count))?;
            let known = CAPTURE.lock().unwrap().0.without.clone();
            if without.iter().flatten().any(|pid| !known.iter().flatten().any(|old| old == pid)) {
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
    let (frame, without) = {
        let capture = CAPTURE.lock().unwrap();
        (capture.0.frame.clone(), capture.0.without.clone())
    };
    let Some(frame) = frame else { return 0 };
    // After taking the frame, so an app that was running by then is noticed.
    if autoreleasepool(|_| exposed(&without)) {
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
