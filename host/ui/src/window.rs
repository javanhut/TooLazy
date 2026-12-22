//! A see-through window that shows a bitmap, for the overlay. Go draws; this only shows
//! the tiles that changed.
use crate::{on_main, top};
use objc2::rc::Retained;
use objc2::{MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{
    NSAccessibility, NSBackingStoreType, NSColor, NSPanel, NSScreenSaverWindowLevel, NSWindowCollectionBehavior, NSWindowStyleMask,
};
use objc2_core_foundation::{CFData, CFString};
use objc2_core_graphics::{CGBitmapInfo, CGColorRenderingIntent, CGColorSpace, CGDataProvider, CGImage, CGImageAlphaInfo};
use objc2_foundation::{NSPoint, NSRect, NSSize};
use objc2_quartz_core::{CALayer, CATransaction};
use std::cell::RefCell;
use std::collections::HashMap;

extern "C" {
    static kCGColorSpaceSRGB: &'static CFString;
}

/// The window, and its tiles by where they are.
pub struct Window {
    panel: Retained<NSPanel>,
    root: Retained<CALayer>,
    tiles: RefCell<HashMap<(i32, i32), Retained<CALayer>>>,
}

/// Opens a window over an area in global points, level above the screen saver's. It stays
/// out of the way of the mouse, and shows up with its first pixels.
#[no_mangle]
pub extern "C" fn host_window(x: f64, y: f64, w: f64, h: f64, level: i32) -> *mut Window {
    let window = on_main(|mtm| {
        let area = NSRect::new(NSPoint::new(x, top(mtm) - y - h), NSSize::new(w, h));
        let panel = bare(mtm, area);
        panel.setLevel(NSScreenSaverWindowLevel + level as isize);
        panel.setHasShadow(false);
        panel.setIgnoresMouseEvents(true);
        panel.setAccessibilityElement(false);
        panel.setCollectionBehavior(panel.collectionBehavior() | NSWindowCollectionBehavior::Stationary);
        let root = CALayer::new();
        if let Some(view) = panel.contentView() {
            view.setLayer(Some(&root));
            view.setWantsLayer(true);
        }
        Box::into_raw(Box::new(Window { panel, root, tiles: RefCell::default() })) as usize
    });
    window as *mut Window
}

/// A window without a frame or a background, on every space, that never takes the focus.
pub fn bare(mtm: MainThreadMarker, area: NSRect) -> Retained<NSPanel> {
    let style = NSWindowStyleMask::Borderless | NSWindowStyleMask::NonactivatingPanel;
    let panel = NSPanel::initWithContentRect_styleMask_backing_defer(NSPanel::alloc(mtm), area, style, NSBackingStoreType::Buffered, false);
    undress(&panel);
    panel
}

pub fn undress(panel: &NSPanel) {
    panel.setBackgroundColor(Some(&NSColor::clearColor()));
    panel.setOpaque(false);
    panel.setHidesOnDeactivate(false);
    // Ours to let go of, not the window's own.
    unsafe { panel.setReleasedWhenClosed(false) };
    panel.setCollectionBehavior(NSWindowCollectionBehavior::CanJoinAllSpaces | NSWindowCollectionBehavior::FullScreenAuxiliary);
}

/// Replaces a tile, in pixels from the window's top left. rgba is premultiplied, and NULL
/// clears it. scale is pixels per point.
#[no_mangle]
pub unsafe extern "C" fn host_pixels(window: *mut Window, x: i32, y: i32, w: i32, h: i32, scale: f64, rgba: *const u8) {
    on_main(|_| {
        let window = &*window;
        let mut tiles = window.tiles.borrow_mut();
        CATransaction::begin();
        CATransaction::setDisableActions(true);
        if rgba.is_null() {
            if let Some(tile) = tiles.remove(&(x, y)) {
                tile.removeFromSuperlayer();
            }
            if tiles.is_empty() {
                window.panel.orderOut(None);
            }
        } else {
            let tile = tiles.entry((x, y)).or_insert_with(|| {
                let tile = CALayer::new();
                window.root.addSublayer(&tile);
                tile
            });
            let (left, bottom) = (x as f64 / scale, window.root.bounds().size.height - (y + h) as f64 / scale);
            tile.setFrame(NSRect::new(NSPoint::new(left, bottom), NSSize::new(w as f64 / scale, h as f64 / scale)));
            tile.setContentsScale(scale);
            if let Some(image) = picture(std::slice::from_raw_parts(rgba, (w * h * 4) as usize), w as usize, h as usize) {
                tile.setContents(Some(image.as_ref()));
            }
            if !window.panel.isVisible() {
                window.panel.orderFrontRegardless();
            }
        }
        CATransaction::commit();
    })
}

pub unsafe fn picture(rgba: &[u8], w: usize, h: usize) -> Option<objc2_core_foundation::CFRetained<CGImage>> {
    let data = CFData::from_bytes(rgba); // a copy
    let provider = CGDataProvider::with_cf_data(Some(&data));
    let space = CGColorSpace::with_name(Some(kCGColorSpaceSRGB));
    let info = CGBitmapInfo(CGImageAlphaInfo::PremultipliedLast.0);
    let intent = CGColorRenderingIntent::RenderingIntentDefault;
    CGImage::new(w, h, 8, 32, w * 4, space.as_deref(), info, provider.as_deref(), std::ptr::null(), false, intent)
}

/// Closes the window, which is gone after.
#[no_mangle]
pub unsafe extern "C" fn host_close(window: *mut Window) {
    on_main(|_| {
        let window = Box::from_raw(window);
        window.panel.orderOut(None);
        window.panel.close();
    })
}
