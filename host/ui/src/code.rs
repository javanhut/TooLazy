//! The window with the code that a phone scans to be paired.
use crate::guide::{floating, insets, stack};
use crate::{on_main, text};
use objc2::rc::Retained;
use objc2::AnyThread;
use objc2_app_kit::{NSAccessibility, NSImage, NSImageView, NSPanel, NSTextField, NSWindowSharingType};
use objc2_foundation::{NSSize, NSString};
use std::cell::RefCell;
use std::ffi::c_char;

thread_local! {
    static CODE: RefCell<Option<Retained<NSPanel>>> = const { RefCell::new(None) };
}

fn close() {
    if let Some(old) = CODE.take() {
        old.close();
    }
}

/// Shows a square picture of side by side pixels, two to a point, until the person closes
/// it or tl_code_close does. It doesn't wait, and replaces the one before.
#[no_mangle]
pub unsafe extern "C" fn tl_code_show(title: *const c_char, detail: *const c_char, rgba: *const u8, side: i32) {
    on_main(|mtm| {
        close();
        let pixels = side.max(0) as usize;
        let Some(drawn) = crate::window::picture(std::slice::from_raw_parts(rgba, pixels * pixels * 4), pixels, pixels) else { return };
        let size = NSSize::new(side as f64 / 2., side as f64 / 2.);
        let image = NSImageView::imageViewWithImage(&NSImage::initWithCGImage_size(NSImage::alloc(), &drawn, size), mtm);
        image.setAccessibilityLabel(Some(&NSString::from_str("Pairing code, for your phone to scan")));
        let label = NSTextField::wrappingLabelWithString(&NSString::from_str(text(detail)), mtm);
        label.setPreferredMaxLayoutWidth(size.width);
        let whole = stack(mtm, &[&image, &label], true, 12.);
        whole.setEdgeInsets(insets(16., 16., 16., 16.));
        let panel = floating(mtm, text(title), whole.fittingSize(), true);
        // The code is for the person's phone, not for programs that record the screen. New
        // versions of macOS don't always heed this, so TooLazy's capture leaves it out too.
        panel.setSharingType(NSWindowSharingType::None);
        panel.setContentView(Some(&whole));
        panel.center();
        panel.orderFrontRegardless();
        CODE.set(Some(panel));
    })
}

/// 1 until it's closed.
#[no_mangle]
pub extern "C" fn tl_code_open() -> i32 {
    on_main(|_| CODE.with_borrow(|code| code.as_ref().is_some_and(|panel| panel.isVisible())) as i32)
}

#[no_mangle]
pub extern "C" fn tl_code_close() {
    on_main(|_| close())
}
