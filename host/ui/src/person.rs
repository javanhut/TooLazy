//! Watching the person's real mouse and keyboard. They always win: any real input ends
//! the current batch, and pressing Escape twice stops the AI until they allow it to
//! resume.
use crate::input::{MARKER, SOURCE_USER_DATA};
use crate::now;
use std::ffi::c_void;
use std::ptr::{null, null_mut};
use std::sync::atomic::{AtomicPtr, Ordering::SeqCst};
use std::sync::Mutex;

pub const DELTA_X: u32 = 4;
pub const DELTA_Y: u32 = 5;
const KEY_CODE: u32 = 9;
const ESCAPE: i64 = 53;

const MOUSE_MOVED: u32 = 5;
const KEY_DOWN: u32 = 10;
const DISABLED_BY_TIMEOUT: u32 = 0xFFFF_FFFE;
const DISABLED_BY_INPUT: u32 = 0xFFFF_FFFF;
/// Mouse buttons, moving, dragging, scrolling and keys going down.
const WATCHED: [u32; 9] = [MOUSE_MOVED, 1, 3, 25, 6, 7, 27, 22, KEY_DOWN];

type Callback = extern "C" fn(*const c_void, u32, *const c_void, *mut c_void) -> *const c_void;

#[link(name = "CoreGraphics", kind = "framework")]
extern "C" {
    fn CGEventTapCreate(at: u32, place: u32, options: u32, mask: u64, callback: Callback, context: *mut c_void) -> *mut c_void;
    fn CGEventTapEnable(tap: *mut c_void, enable: bool);
    fn CGEventTapIsEnabled(tap: *mut c_void) -> bool;
    fn CGEventGetIntegerValueField(event: *const c_void, field: u32) -> i64;
    fn CFMachPortCreateRunLoopSource(allocator: *const c_void, port: *mut c_void, order: isize) -> *mut c_void;
    fn CFRunLoopGetCurrent() -> *mut c_void;
    fn CFRunLoopAddSource(run_loop: *mut c_void, source: *mut c_void, mode: *const c_void);
    fn CFRunLoopRun();
    fn CFRelease(value: *const c_void);
    static kCFRunLoopCommonModes: *const c_void;
}

struct Seen {
    /// Whether watching was ever tried.
    tried: bool,
    input: f64,
    escape: f64,
    stopped: bool,
}
static SEEN: Mutex<Seen> = Mutex::new(Seen { tried: false, input: 0., escape: 0., stopped: false });
static TAP: AtomicPtr<c_void> = AtomicPtr::new(null_mut());

extern "C" fn saw(_proxy: *const c_void, kind: u32, event: *const c_void, _context: *mut c_void) -> *const c_void {
    unsafe {
        if kind == DISABLED_BY_TIMEOUT || kind == DISABLED_BY_INPUT {
            let tap = TAP.load(SeqCst);
            if !tap.is_null() {
                CGEventTapEnable(tap, true);
            }
            return event;
        }
        if CGEventGetIntegerValueField(event, SOURCE_USER_DATA) == MARKER {
            return event;
        }
        if kind == MOUSE_MOVED {
            // Ignore the jitter of a bumped desk.
            let moved = |field| CGEventGetIntegerValueField(event, field).unsigned_abs();
            if moved(DELTA_X) + moved(DELTA_Y) <= 3 {
                return event;
            }
        }
        let mut seen = SEEN.lock().unwrap();
        let now = now();
        seen.input = now;
        if kind == KEY_DOWN && CGEventGetIntegerValueField(event, KEY_CODE) == ESCAPE {
            if now - seen.escape < 0.5 {
                seen.stopped = true;
            }
            seen.escape = now;
        }
    }
    event
}

/// Starts watching real input. 1 on success. Without it there is no way for the person to
/// interrupt, so the engine refuses to act when it fails.
#[no_mangle]
pub unsafe extern "C" fn tl_user_start() -> i32 {
    let mut seen = SEEN.lock().unwrap();
    if !TAP.load(SeqCst).is_null() {
        return 1;
    }
    seen.tried = true;
    let mask = WATCHED.iter().fold(0, |mask, kind| mask | 1u64 << kind);
    // In the session, before anyone else, and only listening.
    let tap = CGEventTapCreate(1, 0, 1, mask, saw, null_mut());
    if tap.is_null() {
        return 0;
    }
    let source = CFMachPortCreateRunLoopSource(null(), tap, 0);
    if source.is_null() {
        CFRelease(tap);
        return 0;
    }
    TAP.store(tap, SeqCst);
    let source = source as usize;
    std::thread::spawn(move || unsafe {
        libc::pthread_set_qos_class_self_np(libc::qos_class_t::QOS_CLASS_USER_INTERACTIVE, 0);
        CFRunLoopAddSource(CFRunLoopGetCurrent(), source as *mut c_void, kCFRunLoopCommonModes);
        CFRunLoopRun();
    });
    1
}

/// 1 while that watch is working. macOS can switch it off; this turns it back on.
#[no_mangle]
pub unsafe extern "C" fn tl_user_watching() -> i32 {
    let tap = TAP.load(SeqCst);
    if tap.is_null() {
        return 0;
    }
    if !CGEventTapIsEnabled(tap) {
        CGEventTapEnable(tap, true);
    }
    CGEventTapIsEnabled(tap) as i32
}

/// Does what pressing Escape twice does.
#[no_mangle]
pub extern "C" fn tl_user_stop() {
    let mut seen = SEEN.lock().unwrap();
    seen.stopped = seen.tried;
}

/// Seconds since the person last touched the mouse or keyboard.
#[no_mangle]
pub extern "C" fn tl_user_idle_seconds() -> f64 {
    let seen = SEEN.lock().unwrap();
    if seen.tried {
        now() - seen.input
    } else {
        1e9
    }
}

/// 0 means carry on, 1 means they stopped the AI, 2 means they took over.
#[no_mangle]
pub extern "C" fn tl_user_check(since: f64) -> i32 {
    let seen = SEEN.lock().unwrap();
    if !seen.tried {
        0
    } else if seen.stopped {
        1
    } else if seen.input > since {
        2
    } else {
        0
    }
}

#[no_mangle]
pub extern "C" fn tl_user_resume() {
    let mut seen = SEEN.lock().unwrap();
    seen.stopped = false;
    seen.input = 0.;
}
