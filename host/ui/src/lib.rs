//! Everything TooLazy does through macOS, as a library of C functions that Go loads.
//! `src/internal/mac/bindings_darwin.go` declares the same functions and structs, so a
//! change here has to be made there too.
//!
//! Rules for all of them:
//! - Text comes in as C strings, and buffers are copied before a function returns.
//! - Text that is returned is allocated with `malloc`, and the caller frees it.
//! - Anything that touches windows runs on the main thread, see [`on_main`].
#![cfg(target_os = "macos")]
// Each function trusts its caller to pass valid pointers, as any C function does.
#![allow(clippy::missing_safety_doc)]

mod apps;
mod ask;
mod audio;
mod ax;
mod capture;
mod code;
mod fixture;
mod guide;
mod input;
mod keyboard;
mod lifecycle;
mod menu;
mod panels;
mod paw;
mod person;
mod secrets;
mod sloth;
mod vision;
mod widget;
mod window;

use objc2::rc::{autoreleasepool, Retained};
use objc2::MainThreadMarker;
use objc2_app_kit::{NSColor, NSScreen};
use objc2_foundation::{NSRect, NSString};
use std::ffi::{c_char, c_void, CStr, CString};
use std::time::{SystemTime, UNIX_EPOCH};

extern "C" {
    static _dispatch_main_q: c_void;
    fn dispatch_sync_f(queue: *const c_void, context: *mut c_void, work: extern "C" fn(*mut c_void));
    fn dispatch_async_f(queue: *const c_void, context: *mut c_void, work: extern "C" fn(*mut c_void));
    fn dispatch_after_f(when: u64, queue: *const c_void, context: *mut c_void, work: extern "C" fn(*mut c_void));
    fn dispatch_time(when: u64, delta: i64) -> u64;
}

/// Runs work on the main thread and waits for it, unless it's already there. The main
/// thread must never wait for something that calls this.
pub fn on_main<R>(work: impl FnOnce(MainThreadMarker) -> R) -> R {
    if let Some(mtm) = MainThreadMarker::new() {
        return autoreleasepool(|_| work(mtm));
    }
    struct Job<F, R>(Option<F>, Option<R>);
    extern "C" fn call<F: FnOnce(MainThreadMarker) -> R, R>(job: *mut c_void) {
        // The caller waits, so its job is still there. Only this uses it meanwhile.
        let job = unsafe { &mut *(job as *mut Job<F, R>) };
        let mtm = MainThreadMarker::new().expect("the main queue runs on the main thread");
        if let Some(work) = job.0.take() {
            job.1 = Some(autoreleasepool(|_| work(mtm)));
        }
    }
    fn pass<F: FnOnce(MainThreadMarker) -> R, R>(job: &mut Job<F, R>) {
        unsafe { dispatch_sync_f(&raw const _dispatch_main_q, job as *mut _ as *mut c_void, call::<F, R>) }
    }
    let mut job = Job(Some(work), None);
    pass(&mut job);
    job.1.expect("the main queue ran it")
}

extern "C" fn call_later<F: FnOnce(MainThreadMarker)>(work: *mut c_void) {
    let work = unsafe { Box::from_raw(work as *mut F) };
    let mtm = MainThreadMarker::new().expect("the main queue runs on the main thread");
    autoreleasepool(|_| work(mtm));
}

/// Runs work on the main thread, without waiting for it.
pub fn soon_on_main<F: FnOnce(MainThreadMarker) + Send + 'static>(work: F) {
    let work = Box::into_raw(Box::new(work)) as *mut c_void;
    unsafe { dispatch_async_f(&raw const _dispatch_main_q, work, call_later::<F>) }
}

/// Runs work on the main thread after some seconds.
pub fn later_on_main<F: FnOnce(MainThreadMarker) + 'static>(_from: MainThreadMarker, seconds: f64, work: F) {
    let work = Box::into_raw(Box::new(work)) as *mut c_void;
    unsafe { dispatch_after_f(dispatch_time(0, (seconds * 1e9) as i64), &raw const _dispatch_main_q, work, call_later::<F>) }
}

/// Something that may move between threads though its type doesn't say so.
pub struct Passed<T>(pub T);
unsafe impl<T> Send for Passed<T> {}

/// Seconds since 1970, matching Go's time.Time.
pub fn now() -> f64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map_or(0., |since| since.as_secs_f64())
}

/// The text of a C string. "" if it's NULL or isn't UTF-8.
pub unsafe fn text<'a>(from: *const c_char) -> &'a str {
    if from.is_null() {
        return "";
    }
    CStr::from_ptr(from).to_str().unwrap_or("")
}

pub unsafe fn ns(from: *const c_char) -> Retained<NSString> {
    NSString::from_str(text(from))
}

/// Copies text into a buffer, as much as fits, cut between characters. The buffer
/// always ends with a 0.
pub unsafe fn put(into: *mut c_char, capacity: usize, text: &str) {
    if into.is_null() || capacity == 0 {
        return;
    }
    let mut length = text.len().min(capacity - 1);
    while !text.is_char_boundary(length) {
        length -= 1;
    }
    std::ptr::copy_nonoverlapping(text.as_ptr(), into as *mut u8, length);
    *into.add(length) = 0;
}

/// Text for the caller to free.
pub fn given(text: &str) -> *mut c_char {
    let text = CString::new(text.replace('\0', "")).unwrap_or_default();
    unsafe { libc::strdup(text.as_ptr()) }
}

/// A color as 0xRRGGBB.
pub fn shade(rgb: i32) -> Retained<NSColor> {
    let part = |shift: i32| ((rgb >> shift) & 255) as f64 / 255.;
    NSColor::colorWithSRGBRed_green_blue_alpha(part(16), part(8), part(0), 1.)
}

/// The display with the menu bar, whose bottom left is where Cocoa counts from.
pub fn first_screen(mtm: MainThreadMarker) -> Option<Retained<NSScreen>> {
    NSScreen::screens(mtm).firstObject()
}

/// How far up the top of the first screen is. Cocoa counts up from its bottom, and
/// everything else down from here.
pub fn top(mtm: MainThreadMarker) -> f64 {
    first_screen(mtm).map_or(0., |screen| max_y(screen.frame()))
}

pub fn max_x(rect: NSRect) -> f64 {
    rect.origin.x + rect.size.width
}
pub fn max_y(rect: NSRect) -> f64 {
    rect.origin.y + rect.size.height
}
pub fn mid_x(rect: NSRect) -> f64 {
    rect.origin.x + rect.size.width / 2.
}
pub fn mid_y(rect: NSRect) -> f64 {
    rect.origin.y + rect.size.height / 2.
}
