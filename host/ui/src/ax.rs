//! Core Foundation and Accessibility. One batched read per element, so a traversal is
//! one round trip to the app rather than thirteen.
use crate::put;
use objc2_foundation::NSNumber;
use std::ffi::{c_char, c_void};
use std::ptr::null;
use std::sync::OnceLock;

pub type CFTypeRef = *const c_void;
type CFStringRef = CFTypeRef;

#[repr(C)]
#[derive(Clone, Copy)]
struct Range {
    location: isize,
    length: isize,
}
#[repr(C)]
#[derive(Clone, Copy, Default)]
struct Pair(f64, f64); // a point or a size
#[repr(C)]
#[derive(Clone, Copy, Default)]
struct Area(Pair, Pair);

#[link(name = "CoreFoundation", kind = "framework")]
extern "C" {
    fn CFRetain(value: CFTypeRef) -> CFTypeRef;
    fn CFRelease(value: CFTypeRef);
    fn CFGetTypeID(value: CFTypeRef) -> usize;
    fn CFEqual(a: CFTypeRef, b: CFTypeRef) -> u8;
    fn CFHash(value: CFTypeRef) -> usize;
    fn CFArrayGetTypeID() -> usize;
    fn CFArrayGetCount(array: CFTypeRef) -> isize;
    fn CFArrayGetValueAtIndex(array: CFTypeRef, index: isize) -> CFTypeRef;
    fn CFArrayContainsValue(array: CFTypeRef, range: Range, value: CFTypeRef) -> u8;
    fn CFArrayCreate(allocator: CFTypeRef, values: *const CFTypeRef, count: isize, callbacks: *const c_void) -> CFTypeRef;
    static kCFTypeArrayCallBacks: c_void;
    fn CFStringGetTypeID() -> usize;
    fn CFStringGetLength(text: CFStringRef) -> isize;
    fn CFStringCreateWithBytes(allocator: CFTypeRef, bytes: *const u8, length: isize, encoding: u32, external: u8) -> CFStringRef;
    fn CFStringCreateWithCharacters(allocator: CFTypeRef, units: *const u16, count: isize) -> CFStringRef;
    fn CFStringCreateWithSubstring(allocator: CFTypeRef, text: CFStringRef, range: Range) -> CFStringRef;
    fn CFStringCreateMutableCopy(allocator: CFTypeRef, most: isize, text: CFStringRef) -> CFStringRef;
    fn CFStringNormalize(text: CFStringRef, form: isize);
    fn CFStringGetBytes(
        text: CFStringRef,
        range: Range,
        encoding: u32,
        instead: u8,
        external: u8,
        into: *mut u8,
        capacity: isize,
        used: *mut isize,
    ) -> isize;
    fn CFBooleanGetTypeID() -> usize;
    fn CFBooleanGetValue(value: CFTypeRef) -> u8;
    fn CFNumberGetTypeID() -> usize;
    static kCFBooleanTrue: CFTypeRef;
}

#[link(name = "ApplicationServices", kind = "framework")]
extern "C" {
    fn AXUIElementGetTypeID() -> usize;
    fn AXUIElementCreateApplication(pid: i32) -> CFTypeRef;
    fn AXUIElementCreateSystemWide() -> CFTypeRef;
    fn AXUIElementCopyAttributeValue(element: CFTypeRef, name: CFStringRef, value: *mut CFTypeRef) -> i32;
    fn AXUIElementCopyMultipleAttributeValues(element: CFTypeRef, names: CFTypeRef, options: u32, values: *mut CFTypeRef) -> i32;
    fn AXUIElementCopyParameterizedAttributeValue(
        element: CFTypeRef,
        name: CFStringRef,
        parameter: CFTypeRef,
        value: *mut CFTypeRef,
    ) -> i32;
    fn AXUIElementIsAttributeSettable(element: CFTypeRef, name: CFStringRef, settable: *mut u8) -> i32;
    fn AXUIElementSetAttributeValue(element: CFTypeRef, name: CFStringRef, value: CFTypeRef) -> i32;
    fn AXUIElementSetMessagingTimeout(element: CFTypeRef, seconds: f32) -> i32;
    fn AXUIElementCopyActionNames(element: CFTypeRef, names: *mut CFTypeRef) -> i32;
    fn AXUIElementCopyElementAtPosition(app: CFTypeRef, x: f32, y: f32, element: *mut CFTypeRef) -> i32;
    fn AXUIElementGetPid(element: CFTypeRef, pid: *mut i32) -> i32;
    fn AXValueGetTypeID() -> usize;
    fn AXValueGetValue(value: CFTypeRef, kind: u32, into: *mut c_void) -> u8;
}

const UTF8: u32 = 0x0800_0100;
const FORM_C: isize = 2;
const AX_POINT: u32 = 1;
const AX_SIZE: u32 = 2;
const AX_RECT: u32 = 3;

/// A value we hold on to, let go of when this goes. It may be NULL.
struct Held(CFTypeRef);
impl Held {
    unsafe fn keep(value: CFTypeRef) -> Held {
        Held(tl_cf_retain(value))
    }
    fn none(&self) -> bool {
        self.0.is_null()
    }
    /// Hands it to the caller, who lets go of it.
    fn give(self) -> CFTypeRef {
        let value = self.0;
        std::mem::forget(self);
        value
    }
}
impl Drop for Held {
    fn drop(&mut self) {
        unsafe { tl_cf_release(self.0) }
    }
}

/// The name of an attribute, made once.
macro_rules! name {
    ($text:literal) => {{
        static NAME: OnceLock<usize> = OnceLock::new();
        *NAME.get_or_init(|| CFStringCreateWithBytes(null(), $text.as_ptr(), $text.len() as isize, UTF8, 0) as usize) as CFStringRef
    }};
}

#[no_mangle]
pub unsafe extern "C" fn tl_cf_retain(value: CFTypeRef) -> CFTypeRef {
    if value.is_null() {
        return null();
    }
    CFRetain(value)
}

#[no_mangle]
pub unsafe extern "C" fn tl_cf_release(value: CFTypeRef) {
    if !value.is_null() {
        CFRelease(value)
    }
}

/// Whether a value is of a type. An attribute an element lacks can come back as an error
/// value instead of NULL, so this is checked before reading anything.
unsafe fn is(value: CFTypeRef, kind: usize) -> bool {
    !value.is_null() && CFGetTypeID(value) == kind
}

#[no_mangle]
pub unsafe extern "C" fn tl_cf_count(array: CFTypeRef) -> i32 {
    if is(array, CFArrayGetTypeID()) {
        CFArrayGetCount(array) as i32
    } else {
        0
    }
}

/// Borrowed: the caller must not release it. NULL when out of range.
#[no_mangle]
pub unsafe extern "C" fn tl_cf_at(array: CFTypeRef, index: i32) -> CFTypeRef {
    if index < 0 || index >= tl_cf_count(array) {
        return null();
    }
    CFArrayGetValueAtIndex(array, index as isize)
}

#[no_mangle]
pub unsafe extern "C" fn tl_cf_hash(value: CFTypeRef) -> usize {
    if value.is_null() {
        0
    } else {
        CFHash(value)
    }
}

#[no_mangle]
pub unsafe extern "C" fn tl_cf_same(a: CFTypeRef, b: CFTypeRef) -> i32 {
    (!a.is_null() && !b.is_null() && CFEqual(a, b) != 0) as i32
}

/// Keeps as much as fits, cutting between characters.
unsafe fn copy_string(value: CFTypeRef, out: &mut [u8]) {
    out[0] = 0;
    if !is(value, CFStringGetTypeID()) {
        return;
    }
    // Composed, so that an accented word always compares equal to itself. Only a bounded
    // part, because a document can be huge.
    let length = CFStringGetLength(value).min(out.len() as isize);
    let part = Held(CFStringCreateWithSubstring(null(), value, Range { location: 0, length }));
    if part.none() {
        return;
    }
    let text = Held(CFStringCreateMutableCopy(null(), 0, part.0));
    if text.none() {
        return;
    }
    CFStringNormalize(text.0, FORM_C);
    let whole = Range { location: 0, length: CFStringGetLength(text.0) };
    let mut used = 0;
    CFStringGetBytes(text.0, whole, UTF8, b'?', 0, out.as_mut_ptr(), out.len() as isize - 1, &mut used);
    out[used as usize] = 0;
}

unsafe fn attribute(element: CFTypeRef, name: CFStringRef) -> Held {
    let mut value = null();
    if !is(element, AXUIElementGetTypeID()) || AXUIElementCopyAttributeValue(element, name, &mut value) != 0 {
        return Held(null());
    }
    Held(value)
}

// These return something the caller releases, or NULL.

#[no_mangle]
pub unsafe extern "C" fn tl_ax_app(pid: i32) -> CFTypeRef {
    AXUIElementCreateApplication(pid)
}
#[no_mangle]
pub unsafe extern "C" fn tl_ax_focused_window(app: CFTypeRef) -> CFTypeRef {
    attribute(app, name!("AXFocusedWindow")).give()
}
#[no_mangle]
pub unsafe extern "C" fn tl_ax_windows(app: CFTypeRef) -> CFTypeRef {
    attribute(app, name!("AXWindows")).give()
}
#[no_mangle]
pub unsafe extern "C" fn tl_ax_focused_element(app: CFTypeRef) -> CFTypeRef {
    attribute(app, name!("AXFocusedUIElement")).give()
}
#[no_mangle]
pub unsafe extern "C" fn tl_ax_parent(element: CFTypeRef) -> CFTypeRef {
    attribute(element, name!("AXParent")).give()
}
#[no_mangle]
pub unsafe extern "C" fn tl_ax_children(element: CFTypeRef) -> CFTypeRef {
    attribute(element, name!("AXChildren")).give()
}
#[no_mangle]
pub unsafe extern "C" fn tl_ax_default_button(window: CFTypeRef) -> CFTypeRef {
    attribute(window, name!("AXDefaultButton")).give()
}

/// Where the text cursor is, at its bottom left in global points. It can have no width.
#[no_mangle]
pub unsafe extern "C" fn tl_caret(element: CFTypeRef, x: *mut f64, y: *mut f64) -> i32 {
    let range = attribute(element, name!("AXSelectedTextRange"));
    if range.none() {
        return 0;
    }
    let mut bounds = null();
    let status = AXUIElementCopyParameterizedAttributeValue(element, name!("AXBoundsForRange"), range.0, &mut bounds);
    let bounds = Held(bounds);
    let mut rect = Area::default();
    if status != 0
        || !is(bounds.0, AXValueGetTypeID())
        || AXValueGetValue(bounds.0, AX_RECT, &mut rect as *mut _ as *mut c_void) == 0
        || rect.1 .1 <= 0.
    {
        return 0;
    }
    *x = rect.0 .0;
    *y = rect.0 .1 + rect.1 .1;
    1
}

/// 1 if the text was inserted, and 0 if the element doesn't support it. After -1, never
/// try again with keystrokes: the app could already have inserted it.
#[no_mangle]
pub unsafe extern "C" fn tl_insert_text(element: CFTypeRef, units: *const u16, count: i32) -> i32 {
    if element.is_null() || units.is_null() || count <= 0 {
        return 0;
    }
    let selected = name!("AXSelectedText");
    let mut writable = 0;
    if AXUIElementIsAttributeSettable(element, selected, &mut writable) != 0 || writable == 0 {
        return 0;
    }
    let text = Held(CFStringCreateWithCharacters(null(), units, count as isize));
    if text.none() || AXUIElementSetAttributeValue(element, selected, text.0) != 0 {
        return -1;
    }
    1
}

unsafe fn has(element: CFTypeRef, name: CFStringRef, wanted: CFTypeRef) -> bool {
    tl_cf_same(attribute(element, name).0, wanted) != 0
}

/// The dialog that has to be answered before the window can be used: a sheet on it, or
/// the window itself if it's modal.
#[no_mangle]
pub unsafe extern "C" fn tl_ax_dialog(window: CFTypeRef) -> CFTypeRef {
    if window.is_null() {
        return null();
    }
    let (role, sheet) = (name!("AXRole"), name!("AXSheet"));
    let children = Held(tl_ax_children(window));
    for index in 0..tl_cf_count(children.0) {
        let child = tl_cf_at(children.0, index);
        if has(child, role, sheet) {
            return CFRetain(child);
        }
    }
    if has(window, name!("AXModal"), kCFBooleanTrue) || has(window, name!("AXSubrole"), name!("AXSystemDialog")) || has(window, role, sheet)
    {
        return CFRetain(window);
    }
    null()
}

/// How long to wait for an app to answer, for every element we ask about.
#[no_mangle]
pub unsafe extern "C" fn tl_ax_set_timeout(seconds: f32) {
    let system = Held(AXUIElementCreateSystemWide());
    if !system.none() {
        AXUIElementSetMessagingTimeout(system.0, seconds);
    }
}

/// Chromium and Electron only build their accessibility tree when asked.
#[no_mangle]
pub unsafe extern "C" fn tl_ax_enable_manual_accessibility(element: CFTypeRef) {
    if !element.is_null() {
        AXUIElementSetAttributeValue(element, name!("AXManualAccessibility"), kCFBooleanTrue);
    }
}

#[no_mangle]
pub unsafe extern "C" fn tl_ax_hit_test(x: f64, y: f64) -> CFTypeRef {
    let system = Held(AXUIElementCreateSystemWide());
    let mut found = null();
    if system.none() || AXUIElementCopyElementAtPosition(system.0, x as f32, y as f32, &mut found) != 0 {
        return null();
    }
    found
}

#[no_mangle]
pub unsafe extern "C" fn tl_ax_pid(element: CFTypeRef) -> i32 {
    let mut pid = 0;
    if !is(element, AXUIElementGetTypeID()) || AXUIElementGetPid(element, &mut pid) != 0 {
        return 0;
    }
    pid
}

unsafe fn read_frame(position: CFTypeRef, size: CFTypeRef) -> Option<Area> {
    let mut area = Area::default();
    let kind = AXValueGetTypeID();
    let read = is(position, kind)
        && is(size, kind)
        && AXValueGetValue(position, AX_POINT, &mut area.0 as *mut _ as *mut c_void) != 0
        && AXValueGetValue(size, AX_SIZE, &mut area.1 as *mut _ as *mut c_void) != 0;
    read.then_some(area)
}

/// Reads the element's position and size again; 1 if both were there.
#[no_mangle]
pub unsafe extern "C" fn tl_ax_frame(element: CFTypeRef, x: *mut f64, y: *mut f64, w: *mut f64, h: *mut f64) -> i32 {
    let (position, size) = (attribute(element, name!("AXPosition")), attribute(element, name!("AXSize")));
    let Some(area) = read_frame(position.0, size.0) else { return 0 };
    (*x, *y, *w, *h) = (area.0 .0, area.0 .1, area.1 .0, area.1 .1);
    1
}

const ROLE_MAX: usize = 64;
const LABEL_MAX: usize = 1024;
const VALUE_MAX: usize = 8192;

/// Everything one traversal step needs, read in a single round trip.
#[repr(C)]
pub struct Element {
    has_frame: i32,
    x: f64,
    y: f64,
    w: f64,
    h: f64,
    selected: i32,
    enabled: i32,
    focused: i32,
    /// A password field.
    secure: i32,
    role: [u8; ROLE_MAX],
    subrole: [u8; ROLE_MAX],
    /// The title, else the description, else the placeholder.
    label: [u8; LABEL_MAX],
    /// The text, or the number written out. Never a password.
    value: [u8; VALUE_MAX],
}

unsafe fn read_bool(value: CFTypeRef, otherwise: bool) -> i32 {
    if is(value, CFBooleanGetTypeID()) {
        (CFBooleanGetValue(value) != 0) as i32
    } else {
        otherwise as i32
    }
}

/// What a buffer holds, up to its 0.
fn filled(text: &[u8]) -> &[u8] {
    &text[..text.iter().position(|byte| *byte == 0).unwrap_or(text.len())]
}

fn is_blank(text: &[u8]) -> bool {
    filled(text).iter().all(|byte| matches!(byte, b' ' | b'\t' | b'\r' | b'\n'))
}

/// children, unless NULL, receives the visible rows if there are any, else the children:
/// an array for the caller to release, or NULL.
#[no_mangle]
pub unsafe extern "C" fn tl_ax_read(element: CFTypeRef, out: *mut Element, children: *mut CFTypeRef) {
    if !children.is_null() {
        *children = null();
    }
    if out.is_null() {
        return;
    }
    out.write_bytes(0, 1);
    let out = &mut *out;
    if !is(element, AXUIElementGetTypeID()) {
        return;
    }
    // The values come back in this order. The last two can be long, so they're only asked
    // for when they're wanted.
    let names = [
        name!("AXRole"),
        name!("AXSubrole"),
        name!("AXTitle"),
        name!("AXDescription"),
        name!("AXValue"),
        name!("AXPosition"),
        name!("AXSize"),
        name!("AXEnabled"),
        name!("AXFocused"),
        name!("AXPlaceholderValue"),
        name!("AXSelected"),
        name!("AXVisibleRows"),
        name!("AXChildren"),
    ];
    let count = names.len() as isize - if children.is_null() { 2 } else { 0 };
    let list = Held(CFArrayCreate(null(), names.as_ptr(), count, &raw const kCFTypeArrayCallBacks));
    if list.none() {
        return;
    }
    let mut values = null();
    let status = AXUIElementCopyMultipleAttributeValues(element, list.0, 0, &mut values);
    let values = Held(values);
    if status != 0 || values.none() || CFArrayGetCount(values.0) != count {
        return;
    }
    let at = |index| CFArrayGetValueAtIndex(values.0, index);

    if let Some(area) = read_frame(at(5), at(6)) {
        out.has_frame = 1;
        (out.x, out.y, out.w, out.h) = (area.0 .0, area.0 .1, area.1 .0, area.1 .1);
    }
    out.enabled = read_bool(at(7), true);
    out.focused = read_bool(at(8), false);
    out.selected = read_bool(at(10), false);
    copy_string(at(0), &mut out.role);
    copy_string(at(1), &mut out.subrole);
    out.secure = tl_cf_same(at(1), name!("AXSecureTextField"));

    // The label is the first of these that says something.
    for index in [2, 3, 9] {
        if is_blank(&out.label) {
            copy_string(at(index), &mut out.label);
        }
    }

    // A password must never be sent to the model.
    let value = at(4);
    if out.secure != 0 {
        put(out.value.as_mut_ptr() as *mut c_char, VALUE_MAX, "(hidden)");
    } else if is(value, CFStringGetTypeID()) {
        copy_string(value, &mut out.value);
    } else if is(value, CFNumberGetTypeID()) || is(value, CFBooleanGetTypeID()) {
        put(out.value.as_mut_ptr() as *mut c_char, VALUE_MAX, &(*(value as *const NSNumber)).stringValue().to_string());
    }

    if !children.is_null() {
        for index in [11, 12] {
            if is(at(index), CFArrayGetTypeID()) {
                *children = CFRetain(at(index));
                break;
            }
        }
    }
}

const CONTROLS: [&[u8]; 9] = [
    b"AXButton",
    b"AXMenuItem",
    b"AXMenuBarItem",
    b"AXLink",
    b"AXPopUpButton",
    b"AXMenuButton",
    b"AXCheckBox",
    b"AXRadioButton",
    b"AXDisclosureTriangle",
];

/// Whether an element says it can be pressed. Web pages and custom interfaces make
/// buttons out of anything, so the role alone isn't enough.
unsafe fn is_pressable(element: CFTypeRef) -> bool {
    let mut actions = null();
    let status = AXUIElementCopyActionNames(element, &mut actions);
    let actions = Held(actions);
    if status != 0 || actions.none() {
        return false;
    }
    CFArrayContainsValue(actions.0, Range { location: 0, length: CFArrayGetCount(actions.0) }, name!("AXPress")) != 0
}

/// Adds a part to a text of parts with spaces between, if it says anything.
unsafe fn append(text: &mut [u8], part: &[u8]) {
    if is_blank(part) {
        return;
    }
    let mut used = filled(text).len();
    if used > 0 && used + 1 < text.len() {
        text[used] = b' ';
        used += 1;
        text[used] = 0;
    }
    let part = std::str::from_utf8(filled(part)).unwrap_or("");
    put(text[used..].as_mut_ptr() as *mut c_char, text.len() - used, part);
}

/// The control at or above an element, within six levels: something that acts when
/// clicked, going by its role or by the actions it offers. found is 0 when there is none,
/// because clicking plain text does nothing.
#[repr(C)]
pub struct Control {
    found: i32,
    role: [u8; ROLE_MAX],
    /// What the control and the things inside it say.
    label: [u8; 2 * LABEL_MAX],
    /// What it says nowhere visible: its help and its identifiers.
    hints: [u8; 2 * LABEL_MAX],
}

#[no_mangle]
pub unsafe extern "C" fn tl_ax_control(element: CFTypeRef, out: *mut Control) {
    if out.is_null() {
        return;
    }
    out.write_bytes(0, 1);
    let out = &mut *out;
    // Clicks often land on the text or icon inside a button, so walk up.
    let mut current = Held::keep(element);
    for _ in 0..6 {
        if current.none() {
            break;
        }
        let mut info = std::mem::MaybeUninit::<Element>::uninit();
        tl_ax_read(current.0, info.as_mut_ptr(), std::ptr::null_mut());
        let info = info.assume_init_ref();
        let role = filled(&info.role);
        if matches!(role, b"AXWindow" | b"AXWebArea" | b"AXApplication") {
            break;
        }
        // Text contributes what it says; other things contribute their label.
        append(&mut out.label, if role == b"AXStaticText" { &info.value } else { &info.label });
        if CONTROLS.contains(&role) || is_pressable(current.0) {
            out.found = 1;
            out.role = info.role;
            for hidden in [name!("AXDescription"), name!("AXHelp"), name!("AXIdentifier"), name!("AXDOMIdentifier")] {
                let mut part = [0; LABEL_MAX];
                copy_string(attribute(current.0, hidden).0, &mut part);
                append(&mut out.hints, &part);
            }
            return;
        }
        current = Held(tl_ax_parent(current.0));
    }
    // No control above the point: clicking plain text triggers nothing.
    out.label[0] = 0;
}

unsafe fn is_inside(element: CFTypeRef, container: CFTypeRef) -> bool {
    let mut current = Held::keep(element);
    for _ in 0..12 {
        if current.none() {
            return false;
        }
        if CFEqual(current.0, container) != 0 {
            return true;
        }
        current = Held(tl_ax_parent(current.0));
    }
    false
}

/// 1 if either element is inside the other, or they are the same.
#[no_mangle]
pub unsafe extern "C" fn tl_ax_related(a: CFTypeRef, b: CFTypeRef) -> i32 {
    (!a.is_null() && !b.is_null() && (is_inside(a, b) || is_inside(b, a))) as i32
}

/// 1 if the element is part of a web page.
#[no_mangle]
pub unsafe extern "C" fn tl_ax_in_web(element: CFTypeRef) -> i32 {
    let mut current = Held::keep(element);
    for _ in 0..40 {
        if current.none() {
            break;
        }
        // Browsers give every element of a page this one, so it usually ends here.
        if !attribute(current.0, name!("AXDOMClassList")).none() || has(current.0, name!("AXRole"), name!("AXWebArea")) {
            return 1;
        }
        current = Held(tl_ax_parent(current.0));
    }
    0
}
