//! Posting mouse and keyboard events.
use objc2_foundation::NSString;
use std::ffi::c_void;
use std::ptr::null;
use std::sync::Mutex;

/// Stamped on every event we post, so the event tap can tell the AI's input from the
/// person's.
pub const MARKER: i64 = 0x746F_6F6C_617A;
pub const SOURCE_USER_DATA: u32 = 42;
const CLICK_STATE: u32 = 1;

type CGEventRef = *const c_void;

#[repr(C)]
#[derive(Clone, Copy, Default)]
struct Point {
    x: f64,
    y: f64,
}

#[link(name = "CoreGraphics", kind = "framework")]
extern "C" {
    fn CGEventSourceCreate(state: i32) -> *const c_void;
    fn CGEventSourceSetLocalEventsSuppressionInterval(source: *const c_void, seconds: f64);
    fn CGEventCreateMouseEvent(source: *const c_void, kind: u32, at: Point, button: u32) -> CGEventRef;
    fn CGEventCreateScrollWheelEvent2(source: *const c_void, units: u32, wheels: u32, one: i32, two: i32, three: i32) -> CGEventRef;
    fn CGEventCreateKeyboardEvent(source: *const c_void, code: u16, down: bool) -> CGEventRef;
    fn CGEventKeyboardSetUnicodeString(event: CGEventRef, count: usize, units: *const u16);
    fn CGEventSetFlags(event: CGEventRef, flags: u64);
    fn CGEventSetIntegerValueField(event: CGEventRef, field: u32, value: i64);
    fn CGEventPost(tap: u32, event: CGEventRef);
    fn CGEventCreate(source: *const c_void) -> CGEventRef;
    fn CGEventGetLocation(event: CGEventRef) -> Point;
    fn CFRelease(value: *const c_void);
}

const MOVED: u32 = 5;
const DRAGGED: u32 = 6;

/// What we are holding down, so it can be let go however the work ends. A button or key
/// that stays down makes the Mac unusable for the person.
struct Holding {
    buttons: [bool; 2], // left, right
    at: Point,
    key: Option<u16>,
}
static HOLDING: Mutex<Holding> = Mutex::new(Holding { buttons: [false; 2], at: Point { x: 0., y: 0. }, key: None });

/// Makes an event and posts it.
unsafe fn post(flags: u64, make: impl FnOnce(*const c_void) -> CGEventRef) {
    let source = CGEventSourceCreate(1); // the hardware's own state
    if source.is_null() {
        return;
    }
    // Never mute the person's own mouse and keyboard.
    CGEventSourceSetLocalEventsSuppressionInterval(source, 0.);
    let event = make(source);
    CFRelease(source);
    if event.is_null() {
        return;
    }
    CGEventSetFlags(event, flags);
    CGEventSetIntegerValueField(event, SOURCE_USER_DATA, MARKER);
    CGEventPost(0, event);
    CFRelease(event);
}

unsafe fn mouse(kind: u32, x: f64, y: f64, right: bool, clicks: i32) {
    post(0, |source| {
        let event = CGEventCreateMouseEvent(source, kind, Point { x, y }, right as u32);
        if !event.is_null() && clicks > 0 {
            CGEventSetIntegerValueField(event, CLICK_STATE, clicks as i64);
        }
        event
    })
}

fn hold_button(x: f64, y: f64, right: bool, held: bool) {
    let mut holding = HOLDING.lock().unwrap();
    holding.buttons[right as usize] = held;
    holding.at = Point { x, y };
}

#[no_mangle]
pub unsafe extern "C" fn tl_mouse_move(x: f64, y: f64) {
    mouse(MOVED, x, y, false, 0)
}

#[no_mangle]
pub unsafe extern "C" fn tl_mouse_down(x: f64, y: f64, right: i32, clicks: i32) {
    hold_button(x, y, right != 0, true);
    mouse(if right != 0 { 3 } else { 1 }, x, y, right != 0, clicks)
}

#[no_mangle]
pub unsafe extern "C" fn tl_mouse_up(x: f64, y: f64, right: i32, clicks: i32) {
    mouse(if right != 0 { 4 } else { 2 }, x, y, right != 0, clicks);
    hold_button(x, y, right != 0, false)
}

#[no_mangle]
pub unsafe extern "C" fn tl_mouse_drag(x: f64, y: f64) {
    hold_button(x, y, false, true);
    mouse(DRAGGED, x, y, false, 1)
}

#[no_mangle]
pub unsafe extern "C" fn tl_scroll(dx: f64, dy: f64) {
    // In pixels, down and right. `as` keeps what's too large within bounds.
    post(0, |source| CGEventCreateScrollWheelEvent2(source, 0, 2, -dy as i32, -dx as i32, 0))
}

#[no_mangle]
pub unsafe extern "C" fn tl_key(code: u16, flags: u64, down: i32) {
    HOLDING.lock().unwrap().key = (down != 0).then_some(code);
    post(flags, |source| CGEventCreateKeyboardEvent(source, code, down != 0))
}

/// Lets go of any mouse button or key we are still holding down.
#[no_mangle]
pub unsafe extern "C" fn tl_release_held() {
    let (buttons, at, key) = {
        let holding = HOLDING.lock().unwrap();
        (holding.buttons, holding.at, holding.key)
    };
    for right in [0, 1] {
        if buttons[right as usize] {
            tl_mouse_up(at.x, at.y, right, 1);
        }
    }
    if let Some(key) = key {
        tl_key(key, 0, 0);
    }
}

/// Types one character's UTF-16 units, pressing and releasing once.
#[no_mangle]
pub unsafe extern "C" fn tl_type_utf16(units: *const u16, count: i32) {
    if units.is_null() || count <= 0 {
        return;
    }
    for down in [true, false] {
        post(0, |source| {
            let event = CGEventCreateKeyboardEvent(source, 0, down);
            if !event.is_null() {
                CGEventKeyboardSetUnicodeString(event, count as usize, units);
            }
            event
        })
    }
}

/// Splits text into characters as a person sees them, so an emoji made of several code
/// points stays whole. lengths needs room for count entries and receives the units in
/// each. Returns how many there are.
#[no_mangle]
pub unsafe extern "C" fn tl_characters(units: *const u16, count: i32, lengths: *mut i32) -> i32 {
    if units.is_null() || lengths.is_null() || count <= 0 {
        return 0;
    }
    objc2::rc::autoreleasepool(|_| {
        let units = std::ptr::NonNull::new_unchecked(units as *mut u16);
        let text = NSString::stringWithCharacters_length(units, count as usize);
        let (mut found, mut at) = (0, 0);
        while at < text.length() {
            let range = text.rangeOfComposedCharacterSequenceAtIndex(at);
            *lengths.add(found) = range.length as i32;
            found += 1;
            at = range.location + range.length;
        }
        found as i32
    })
}

/// Moves the mouse the way a person would, as far as we can tell. For tests.
#[no_mangle]
pub unsafe extern "C" fn fixture_nudge() {
    let now = CGEventCreate(null());
    let at = CGEventGetLocation(now);
    CFRelease(now);
    let event = CGEventCreateMouseEvent(null(), MOVED, Point { x: at.x + 20., y: at.y + 20. }, 0);
    CGEventSetIntegerValueField(event, crate::person::DELTA_X, 20);
    CGEventSetIntegerValueField(event, crate::person::DELTA_Y, 20);
    CGEventPost(0, event);
    CFRelease(event);
}
