//! The person's own keyboard layout. Key codes are physical positions, so a shortcut only
//! produces the right character with the layout actually in use.
use crate::{on_main, put};
use std::cell::Cell;
use std::ffi::{c_char, c_void};
use std::ptr::null;

#[link(name = "Carbon", kind = "framework")]
extern "C" {
    fn TISCopyCurrentASCIICapableKeyboardLayoutInputSource() -> *const c_void;
    fn TISGetInputSourceProperty(source: *const c_void, key: *const c_void) -> *const c_void;
    static kTISPropertyUnicodeKeyLayoutData: *const c_void;
    fn LMGetKbdType() -> u8;
}
#[link(name = "CoreServices", kind = "framework")]
extern "C" {
    fn UCKeyTranslate(
        layout: *const u8,
        code: u16,
        action: u16,
        modifiers: u32,
        keyboard: u32,
        options: u32,
        dead: *mut u32,
        capacity: usize,
        length: *mut usize,
        units: *mut u16,
    ) -> i32;
}
#[link(name = "CoreFoundation", kind = "framework")]
extern "C" {
    fn CFRetain(value: *const c_void) -> *const c_void;
    fn CFRelease(value: *const c_void);
    fn CFDataGetBytePtr(data: *const c_void) -> *const u8;
}

thread_local! {
    // It can only be read on the main thread, so it's kept there for later.
    static LAYOUT: Cell<*const c_void> = const { Cell::new(null()) };
}

unsafe fn load() {
    let old = LAYOUT.replace(null());
    if !old.is_null() {
        CFRelease(old);
    }
    let source = TISCopyCurrentASCIICapableKeyboardLayoutInputSource();
    if source.is_null() {
        return;
    }
    let layout = TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData);
    if !layout.is_null() {
        LAYOUT.set(CFRetain(layout));
    }
    CFRelease(source);
}

/// Reads the layout in use. 1 on success.
#[no_mangle]
pub unsafe extern "C" fn tl_keyboard_load() -> i32 {
    on_main(|_| {
        load();
        !LAYOUT.get().is_null() as i32
    })
}

/// What a key types with or without Shift, and how many bytes that is: 0 when it types
/// nothing.
#[no_mangle]
pub unsafe extern "C" fn tl_key_char(code: u16, shift: i32, out: *mut c_char, capacity: i32) -> i32 {
    if capacity <= 0 {
        return 0;
    }
    *out = 0;
    on_main(|_| {
        if LAYOUT.get().is_null() {
            load();
        }
        if LAYOUT.get().is_null() {
            return 0;
        }
        let layout = CFDataGetBytePtr(LAYOUT.get());
        if layout.is_null() {
            return 0;
        }
        let (mut dead, mut length, mut units) = (0, 0, [0u16; 4]);
        let modifiers = if shift != 0 { 2 } else { 0 };
        // Key down, and no dead keys.
        let status = UCKeyTranslate(layout, code, 0, modifiers, LMGetKbdType() as u32, 1, &mut dead, 4, &mut length, units.as_mut_ptr());
        let Ok(text) = String::from_utf16(&units[..length.min(4)]) else { return 0 };
        if status != 0 || text.len() >= capacity as usize {
            return 0;
        }
        // The caller only asks for what a person could type with one key.
        let text = text.split('\0').next().unwrap_or("");
        put(out, capacity as usize, text);
        text.len() as i32
    })
}
