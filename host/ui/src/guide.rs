//! The helper for permissions that take adding an app to a list in System Settings:
//! TooLazy's icon in a small window beside that list, for the person to drag there.
use crate::{first_screen, max_x, max_y, mid_x, mid_y, on_main, text, top};
use block2::RcBlock;
use objc2::rc::Retained;
use objc2::runtime::{AnyObject, ProtocolObject};
use objc2::{define_class, msg_send, AnyThread, DefinedClass, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{
    NSAccessibilityImageRole, NSBackingStoreType, NSCompositingOperation, NSCursor, NSDragOperation, NSDraggingContext, NSDraggingItem,
    NSDraggingSession, NSDraggingSource, NSEvent, NSFloatingWindowLevel, NSFont, NSImage, NSLayoutAttribute, NSPanel, NSRunningApplication,
    NSScreen, NSStackView, NSTextField, NSUserInterfaceLayoutOrientation, NSView, NSWindowCollectionBehavior, NSWindowStyleMask,
    NSWorkspace,
};
use objc2_foundation::{
    ns_string, NSArray, NSBundle, NSDictionary, NSEdgeInsets, NSNumber, NSObjectProtocol, NSPoint, NSRect, NSRunLoop, NSRunLoopCommonModes,
    NSSize, NSString, NSTimer, NSURL,
};
use std::cell::{Cell, RefCell};
use std::ffi::c_char;
use std::ptr::NonNull;

const ICON: f64 = 64.;

extern "C" {
    fn CGWindowListCopyWindowInfo(options: u32, relative: u32) -> *mut NSArray<NSDictionary<NSString, AnyObject>>;
    fn CGRectMakeWithDictionaryRepresentation(from: *const AnyObject, rect: *mut NSRect) -> bool;
}

struct Dragged {
    path: String,
    image: Retained<NSImage>,
}

define_class!(
    #[unsafe(super(NSView))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyIcon"]
    #[ivars = Dragged]
    struct Icon;

    impl Icon {
        #[unsafe(method(intrinsicContentSize))]
        fn intrinsic_content_size(&self) -> NSSize {
            NSSize::new(ICON, ICON)
        }
        #[unsafe(method(acceptsFirstMouse:))]
        fn accepts_first_mouse(&self, _event: Option<&NSEvent>) -> bool {
            true
        }
        #[unsafe(method(mouseDownCanMoveWindow))]
        fn mouse_down_can_move_window(&self) -> bool {
            false
        }
        #[unsafe(method(resetCursorRects))]
        fn reset_cursor_rects(&self) {
            self.addCursorRect_cursor(self.bounds(), &NSCursor::openHandCursor());
        }
        #[unsafe(method(drawRect:))]
        fn draw_rect(&self, _dirty: NSRect) {
            self.ivars().image.drawInRect_fromRect_operation_fraction(self.bounds(), NSRect::ZERO, NSCompositingOperation::SourceOver, 1.);
        }
        // Without this, a drag wouldn't be reported to us.
        #[unsafe(method(mouseDown:))]
        fn mouse_down(&self, _event: &NSEvent) {}

        #[unsafe(method(mouseDragged:))]
        fn mouse_dragged(&self, event: &NSEvent) {
            if DRAGGING.replace(true) {
                return;
            }
            let app = NSURL::fileURLWithPath(&NSString::from_str(&self.ivars().path));
            let item = NSDraggingItem::initWithPasteboardWriter(NSDraggingItem::alloc(), ProtocolObject::from_ref(&*app));
            unsafe { item.setDraggingFrame_contents(self.bounds(), Some(&self.ivars().image)) };
            self.beginDraggingSessionWithItems_event_source(&NSArray::from_retained_slice(&[item]), event, ProtocolObject::from_ref(self));
        }

        #[unsafe(method(isAccessibilityElement))]
        fn is_accessibility_element(&self) -> bool {
            true
        }
        #[unsafe(method_id(accessibilityRole))]
        fn accessibility_role(&self) -> Option<Retained<NSString>> {
            Some(NSString::from_str(&unsafe { NSAccessibilityImageRole }.to_string()))
        }
        #[unsafe(method_id(accessibilityLabel))]
        fn accessibility_label(&self) -> Option<Retained<NSString>> {
            Some(NSString::from_str("TooLazy, to drag into the list in System Settings"))
        }
    }

    unsafe impl NSObjectProtocol for Icon {}

    unsafe impl NSDraggingSource for Icon {
        #[unsafe(method(draggingSession:sourceOperationMaskForDraggingContext:))]
        fn allowed(&self, _session: &NSDraggingSession, context: NSDraggingContext) -> NSDragOperation {
            if context == NSDraggingContext::OutsideApplication {
                NSDragOperation::Copy
            } else {
                NSDragOperation::None
            }
        }
        #[unsafe(method(draggingSession:endedAtPoint:operation:))]
        fn ended(&self, _session: &NSDraggingSession, _at: NSPoint, _operation: NSDragOperation) {
            DRAGGING.set(false);
        }
    }
);

thread_local! {
    static GUIDE: RefCell<Option<(Retained<NSPanel>, Retained<NSTimer>)>> = const { RefCell::new(None) };
    /// Where we put it last.
    static PLACED: Cell<NSPoint> = const { Cell::new(NSPoint::ZERO) };
    static DRAGGING: Cell<bool> = const { Cell::new(false) };
}

/// Where System Settings is, in Cocoa's coordinates. This needs no permission.
fn settings_area(mtm: MainThreadMarker) -> Option<NSRect> {
    let settings =
        NSRunningApplication::runningApplicationsWithBundleIdentifier(ns_string!("com.apple.systempreferences")).firstObject()?;
    // On the screen, without the desktop.
    let windows = unsafe { Retained::from_raw(CGWindowListCopyWindowInfo(1 | 16, 0)) }?;
    for window in windows.iter() {
        let number =
            |key: &NSString| window.objectForKey(key).and_then(|value| value.downcast::<NSNumber>().ok()).map(|value| value.intValue());
        if number(ns_string!("kCGWindowOwnerPID")) != Some(settings.processIdentifier()) || number(ns_string!("kCGWindowLayer")) != Some(0)
        {
            continue;
        }
        let Some(raw) = window.objectForKey(ns_string!("kCGWindowBounds")) else { continue };
        let mut area = NSRect::ZERO;
        // A low one is a question on top of it.
        if unsafe { CGRectMakeWithDictionaryRepresentation(&*raw, &mut area) } && area.size.height >= 300. {
            area.origin.y = top(mtm) - max_y(area);
            return Some(area);
        }
    }
    None
}

fn contains(area: NSRect, x: f64, y: f64) -> bool {
    x >= area.origin.x && x < max_x(area) && y >= area.origin.y && y < max_y(area)
}

/// Puts the window below System Settings, or over its bottom edge if there's no room,
/// which leaves the list free. Until that's open, it's at the bottom of the screen.
fn place(mtm: MainThreadMarker, guide: &NSPanel) {
    let settings = settings_area(mtm);
    let holding = settings.and_then(|area| NSScreen::screens(mtm).iter().find(|screen| contains(screen.frame(), mid_x(area), mid_y(area))));
    let Some(screen) = holding.or_else(|| first_screen(mtm)) else { return };
    let (area, size) = (screen.visibleFrame(), guide.frame().size);
    let x = mid_x(settings.unwrap_or(area)) - size.width / 2.;
    let y = settings.map_or(area.origin.y + 80., |settings| settings.origin.y - size.height - 8.);
    let x = x.min(max_x(area) - size.width - 8.).max(area.origin.x + 8.);
    let y = y.min(max_y(area) - size.height - 8.).max(area.origin.y + 8.);
    guide.setFrameOrigin(NSPoint::new(x, y));
    PLACED.set(guide.frame().origin);
}

fn close() {
    if let Some((guide, follow)) = GUIDE.take() {
        follow.invalidate();
        guide.orderOut(None);
    }
    DRAGGING.set(false);
}

/// Words that stack up, as wide as they need to be.
pub fn stack(mtm: MainThreadMarker, views: &[&NSView], vertical: bool, spacing: f64) -> Retained<NSStackView> {
    let stack = NSStackView::stackViewWithViews(&NSArray::from_slice(views), mtm);
    stack.setOrientation(if vertical { NSUserInterfaceLayoutOrientation::Vertical } else { NSUserInterfaceLayoutOrientation::Horizontal });
    stack.setSpacing(spacing);
    stack
}

pub fn insets(top: f64, left: f64, bottom: f64, right: f64) -> NSEdgeInsets {
    NSEdgeInsets { top, left, bottom, right }
}

/// A small titled window that floats and doesn't take the focus.
pub fn floating(mtm: MainThreadMarker, title: &str, size: NSSize, closable: bool) -> Retained<NSPanel> {
    let mut style = NSWindowStyleMask::Titled | NSWindowStyleMask::NonactivatingPanel;
    if closable {
        style |= NSWindowStyleMask::Closable | NSWindowStyleMask::UtilityWindow;
    }
    let area = NSRect::new(NSPoint::ZERO, size);
    let panel = NSPanel::initWithContentRect_styleMask_backing_defer(NSPanel::alloc(mtm), area, style, NSBackingStoreType::Buffered, false);
    panel.setTitle(&NSString::from_str(title));
    panel.setLevel(NSFloatingWindowLevel);
    panel.setHidesOnDeactivate(false);
    unsafe { panel.setReleasedWhenClosed(false) };
    if closable {
        panel.setCollectionBehavior(NSWindowCollectionBehavior::CanJoinAllSpaces | NSWindowCollectionBehavior::FullScreenAuxiliary);
    }
    panel
}

/// Shows our app's icon beside System Settings, for the person to drag into the list
/// there. text says what it's for. Does nothing unless we run from an app bundle. The
/// person's drag only arrives while tl_run is running.
#[no_mangle]
pub unsafe extern "C" fn tl_guide_show(detail: *const c_char) {
    on_main(|mtm| {
        close();
        let path = NSBundle::mainBundle().bundlePath().to_string();
        if !path.ends_with(".app") {
            return; // there's no app to drag
        }
        let size = NSSize::new(ICON, ICON);
        let image = NSWorkspace::sharedWorkspace().iconForFile(&NSString::from_str(&path));
        image.setSize(size);
        let icon = Icon::alloc(mtm).set_ivars(Dragged { path, image });
        let icon: Retained<Icon> = msg_send![super(icon), initWithFrame: NSRect::new(NSPoint::ZERO, size)];
        icon.setToolTip(Some(ns_string!("Drag me into the list")));
        icon.widthAnchor().constraintEqualToConstant(ICON).setActive(true);
        icon.heightAnchor().constraintEqualToConstant(ICON).setActive(true);

        let heading = NSTextField::labelWithString(ns_string!("Drag TooLazy into the list"), mtm);
        heading.setFont(Some(&NSFont::boldSystemFontOfSize(14.)));
        let detail = NSTextField::wrappingLabelWithString(&NSString::from_str(text(detail)), mtm);
        detail.setPreferredMaxLayoutWidth(280.);
        let words = stack(mtm, &[&heading, &detail], true, 4.);
        words.setAlignment(NSLayoutAttribute::Leading);
        let whole = stack(mtm, &[&icon, &words], false, 14.);
        whole.setEdgeInsets(insets(12., 16., 16., 16.));

        let guide = floating(mtm, "TooLazy", whole.fittingSize(), true);
        guide.setContentView(Some(&whole));
        guide.orderFrontRegardless();
        place(mtm, &guide);

        // System Settings takes a moment to open, and the person may move it.
        let followed = guide.clone();
        let follow = RcBlock::new(move |_: NonNull<NSTimer>| {
            // Once they've put it somewhere, it stays there.
            if !DRAGGING.get() && followed.isVisible() && followed.frame().origin == PLACED.get() {
                place(mtm, &followed);
            }
        });
        let timer = NSTimer::timerWithTimeInterval_repeats_block(0.3, true, &follow);
        NSRunLoop::mainRunLoop().addTimer_forMode(&timer, NSRunLoopCommonModes);
        GUIDE.set(Some((guide, timer)));
    })
}

#[no_mangle]
pub extern "C" fn tl_guide_hide() {
    on_main(|_| close())
}
