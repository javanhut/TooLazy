//! The app itself, its permissions, and the displays.
use crate::{ns, on_main, put, text};
use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::ProtocolObject;
use objc2::{define_class, msg_send, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{NSAlert, NSApplication, NSApplicationActivationPolicy, NSApplicationDelegate, NSRunningApplication, NSWorkspace};
use objc2_foundation::{ns_string, NSDictionary, NSNotification, NSNumber, NSObject, NSObjectProtocol, NSString, NSURL};
use std::cell::RefCell;
use std::ffi::{c_char, c_int, c_void};
use std::ptr::{null, null_mut};

#[repr(C)]
struct Bounds {
    x: f64,
    y: f64,
    w: f64,
    h: f64,
}

#[link(name = "ApplicationServices", kind = "framework")]
extern "C" {
    fn AXIsProcessTrusted() -> u8;
    fn AXIsProcessTrustedWithOptions(options: *const NSDictionary<NSString, NSNumber>) -> u8;
    fn CGPreflightScreenCaptureAccess() -> bool;
    fn CGRequestScreenCaptureAccess() -> bool;
    fn CGGetActiveDisplayList(capacity: u32, ids: *mut u32, count: *mut u32) -> i32;
    fn CGMainDisplayID() -> u32;
    fn CGDisplayBounds(id: u32) -> Bounds;
    fn CGDisplayCopyDisplayMode(id: u32) -> *const c_void;
    fn CGDisplayModeGetWidth(mode: *const c_void) -> usize;
    fn CGDisplayModeGetPixelWidth(mode: *const c_void) -> usize;
    fn CGDisplayModeRelease(mode: *const c_void);
}

define_class!(
    #[unsafe(super(NSObject))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyDelegate"]
    struct Delegate;

    unsafe impl NSObjectProtocol for Delegate {}

    unsafe impl NSApplicationDelegate for Delegate {
        // Opening the app while it runs only sends it this. Without a Dock icon, it's how
        // the person gets back a hidden sloth, or a question that's behind other windows.
        #[unsafe(method(applicationShouldHandleReopen:hasVisibleWindows:))]
        fn reopened(&self, app: &NSApplication, _visible: bool) -> bool {
            crate::widget::tl_widget_show(1);
            if let Some(question) = app.modalWindow() {
                #[allow(deprecated)]
                app.activateIgnoringOtherApps(true);
                question.makeKeyAndOrderFront(None);
            }
            false
        }

        // Quitting from outside, as when logging out, doesn't go through Go.
        #[unsafe(method(applicationWillTerminate:))]
        fn quitting(&self, _notification: &NSNotification) {
            unsafe { crate::input::tl_release_held() }
        }
    }
);

thread_local! {
    // The app doesn't hold on to its delegate.
    static DELEGATE: RefCell<Option<Retained<Delegate>>> = const { RefCell::new(None) };
}

/// Sets up the app, without a Dock icon and without taking the focus. Call it on the main
/// thread before tl_run and before anything that shows a window.
#[no_mangle]
pub extern "C" fn tl_prepare() {
    let mtm = MainThreadMarker::new().expect("tl_prepare is for the main thread");
    let app = NSApplication::sharedApplication(mtm);
    let delegate: Retained<Delegate> = unsafe { msg_send![Delegate::alloc(mtm), init] };
    app.setDelegate(Some(ProtocolObject::from_ref(&*delegate)));
    DELEGATE.set(Some(delegate));
    app.setActivationPolicy(NSApplicationActivationPolicy::Accessory);
}

/// Runs the app's loop. Never returns. Call it on the main thread.
#[no_mangle]
pub extern "C" fn tl_run() {
    let mtm = MainThreadMarker::new().expect("tl_run is for the main thread");
    autoreleasepool(|_| NSApplication::sharedApplication(mtm).run());
}

#[no_mangle]
pub unsafe extern "C" fn tl_trusted_ax() -> i32 {
    (AXIsProcessTrusted() != 0) as i32
}
#[no_mangle]
pub unsafe extern "C" fn tl_trusted_screen() -> i32 {
    CGPreflightScreenCaptureAccess() as i32
}
#[no_mangle]
pub unsafe extern "C" fn tl_request_ax() {
    let options = NSDictionary::from_slices(&[ns_string!("AXTrustedCheckOptionPrompt")], &[&*NSNumber::new_bool(true)]);
    AXIsProcessTrustedWithOptions(&*options);
}
#[no_mangle]
pub unsafe extern "C" fn tl_request_screen() {
    CGRequestScreenCaptureAccess();
}

extern "C" {
    // libc doesn't have these for macOS.
    fn posix_spawnattr_setsigmask(attributes: *mut libc::posix_spawnattr_t, mask: *const libc::sigset_t) -> c_int;
    fn _NSGetEnviron() -> *const *const *mut c_char;
}

/// Starts this process over as its own app, with the same process id and files, so
/// permissions go to it instead of to the app that started it. Only returns, with an
/// errno, if that fails. arguments ends with NULL.
#[no_mangle]
pub unsafe extern "C" fn tl_restart(path: *const c_char, arguments: *const *mut c_char) -> i32 {
    // Not in any public header, but what LLDB, iTerm2 and Firefox use for this. If it's
    // ever gone, we go on with the permissions of whoever started us.
    let disclaim = libc::dlsym(libc::RTLD_DEFAULT, c"responsibility_spawnattrs_setdisclaim".as_ptr());
    if disclaim.is_null() {
        return libc::ENOSYS;
    }
    let disclaim: extern "C" fn(*mut libc::posix_spawnattr_t, c_int) -> c_int = std::mem::transmute(disclaim);
    let mut attributes: libc::posix_spawnattr_t = null_mut();
    let problem = libc::posix_spawnattr_init(&mut attributes);
    if problem != 0 {
        return problem;
    }
    let mut none = 0;
    libc::sigemptyset(&mut none);
    // SETEXEC replaces this process instead of starting another, so the terminal, the
    // pipes of an AI app, signals and the exit code all keep working.
    let flags = libc::POSIX_SPAWN_SETEXEC | libc::POSIX_SPAWN_SETSIGMASK;
    let mut problem = posix_spawnattr_setsigmask(&mut attributes, &none);
    if problem == 0 {
        problem = libc::posix_spawnattr_setflags(&mut attributes, flags as i16);
    }
    if problem == 0 {
        problem = disclaim(&mut attributes, 1);
    }
    if problem == 0 {
        problem = libc::posix_spawn(null_mut(), path, null(), &attributes, arguments, *_NSGetEnviron());
    }
    libc::posix_spawnattr_destroy(&mut attributes);
    problem // only reached if it didn't work
}

/// The name of the app that started us, whose permissions ours are unless tl_restart
/// changed that. 0 if unknown.
#[no_mangle]
pub unsafe extern "C" fn tl_launcher(out: *mut c_char, capacity: i32) -> i32 {
    autoreleasepool(|_| {
        let mut pid = libc::getppid();
        for _ in 0..32 {
            if pid <= 1 {
                break;
            }
            if let Some(app) = NSRunningApplication::runningApplicationWithProcessIdentifier(pid) {
                if let (Some(_), Some(name)) = (app.bundleURL(), app.localizedName()) {
                    put(out, capacity as usize, &name.to_string());
                    return 1;
                }
            }
            let mut info: libc::proc_bsdinfo = std::mem::zeroed();
            let size = std::mem::size_of_val(&info) as i32;
            if libc::proc_pidinfo(pid, libc::PROC_PIDTBSDINFO, 0, &mut info as *mut _ as *mut c_void, size) != size {
                break;
            }
            pid = info.pbi_ppid as i32;
        }
        0
    })
}

/// Shows a message, and waits until the person has read it.
#[no_mangle]
pub unsafe extern "C" fn tl_alert(text: *const c_char) {
    on_main(|mtm| {
        let alert = NSAlert::new(mtm);
        alert.setMessageText(ns_string!("TooLazy"));
        alert.setInformativeText(&ns(text));
        #[allow(deprecated)]
        NSApplication::sharedApplication(mtm).activateIgnoringOtherApps(true);
        alert.runModal();
    })
}

fn open(address: &str) -> bool {
    autoreleasepool(|_| NSURL::URLWithString(&NSString::from_str(address)).is_some_and(|url| NSWorkspace::sharedWorkspace().openURL(&url)))
}

/// Opens System Settings at a page of Privacy & Security, such as "Microphone".
#[no_mangle]
pub unsafe extern "C" fn tl_open_privacy(page: *const c_char) {
    open(&format!("x-apple.systempreferences:com.apple.preference.security?Privacy_{}", text(page)));
}

/// Shows Voice Control in System Settings, for the person to turn on if they like.
#[no_mangle]
pub extern "C" fn tl_open_voice_control() {
    if !open("x-apple.systempreferences:com.apple.Accessibility-Settings.extension?VoiceControl") {
        open("x-apple.systempreferences:com.apple.preference.universalaccess?VoiceControl");
    }
}

#[repr(C)]
pub struct Display {
    id: u32,
    /// Global points, from the main display's top left.
    x: f64,
    y: f64,
    w: f64,
    h: f64,
    /// Pixels per point.
    scale: f64,
    main: i32,
}

/// Fills out with the displays that are on, the main one first. Returns how many were
/// written.
#[no_mangle]
pub unsafe extern "C" fn tl_displays(out: *mut Display, capacity: i32) -> i32 {
    let (mut ids, mut count) = ([0; 16], 0);
    if out.is_null() || CGGetActiveDisplayList(16, ids.as_mut_ptr(), &mut count) != 0 {
        return 0;
    }
    let first = CGMainDisplayID();
    let mut ids = ids[..count as usize].to_vec();
    ids.sort_by_key(|id| *id != first); // stable, so the others keep their order
    ids.truncate(capacity.max(0) as usize);
    for (index, id) in ids.iter().enumerate() {
        let bounds = CGDisplayBounds(*id);
        let mut scale = 1.;
        let mode = CGDisplayCopyDisplayMode(*id);
        if !mode.is_null() {
            let points = CGDisplayModeGetWidth(mode);
            if points > 0 {
                scale = CGDisplayModeGetPixelWidth(mode) as f64 / points as f64;
            }
            CGDisplayModeRelease(mode);
        }
        let main = (*id == first) as i32;
        out.add(index).write(Display { id: *id, x: bounds.x, y: bounds.y, w: bounds.w, h: bounds.h, scale, main });
    }
    ids.len() as i32
}
