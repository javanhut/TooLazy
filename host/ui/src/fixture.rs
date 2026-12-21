//! A small app for the live tests to use, so they never touch anyone's real windows. It
//! writes a line to stdout for everything that happens to it.
use crate::guide::{insets, stack};
use crate::{mid_x, mid_y, text};
use block2::RcBlock;
use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::{AnyObject, ProtocolObject};
use objc2::{define_class, msg_send, sel, DefinedClass, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{
    NSAlert, NSAlertFirstButtonReturn, NSApplication, NSApplicationActivationPolicy, NSApplicationDelegate, NSBackingStoreType, NSButton,
    NSColor, NSControlTextEditingDelegate, NSEvent, NSRectFill, NSScreen, NSTextField, NSTextFieldDelegate, NSView, NSWindow,
    NSWindowStyleMask,
};
use objc2_foundation::{ns_string, NSNotification, NSObject, NSObjectProtocol, NSPoint, NSRect, NSSize, NSString};
use std::cell::OnceCell;
use std::ffi::c_char;
use std::io::Write;

fn report(what: &str) {
    let mut out = std::io::stdout();
    let _ = writeln!(out, "{what}").and_then(|_| out.flush());
}

const TARGET: NSRect = NSRect::new(NSPoint::new(150., 100.), NSSize::new(100., 60.));

define_class!(
    #[unsafe(super(NSView))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyFixtureCanvas"]
    struct Canvas;

    impl Canvas {
        #[unsafe(method(isFlipped))]
        fn is_flipped(&self) -> bool {
            true
        }
        #[unsafe(method(isAccessibilityElement))]
        fn is_accessibility_element(&self) -> bool {
            false
        }
        #[unsafe(method(drawRect:))]
        fn draw_rect(&self, _dirty: NSRect) {
            NSColor::darkGrayColor().setFill();
            NSRectFill(self.bounds());
            NSColor::systemGreenColor().setFill();
            NSRectFill(TARGET);
        }
        #[unsafe(method(mouseDown:))]
        fn mouse_down(&self, event: &NSEvent) {
            let at = self.convertPoint_fromView(event.locationInWindow(), None);
            let hit = (150. ..250.).contains(&at.x) && (100. ..160.).contains(&at.y);
            report(if hit { "canvas hit" } else { "canvas missed" });
        }
    }
);

struct State {
    canvas: bool,
    second: bool,
    window: OnceCell<Retained<NSWindow>>,
    field: OnceCell<Retained<NSTextField>>,
}

define_class!(
    #[unsafe(super(NSObject))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyFixture"]
    #[ivars = State]
    struct Fixture;

    impl Fixture {
        #[unsafe(method(deletePressed:))]
        fn delete_pressed(&self, _sender: Option<&AnyObject>) {
            report("deleted");
        }
        #[unsafe(method(plainPressed:))]
        fn plain_pressed(&self, _sender: Option<&AnyObject>) {
            report("plain");
        }
        #[unsafe(method(askPressed:))]
        fn ask_pressed(&self, _sender: Option<&AnyObject>) {
            let alert = NSAlert::new(self.mtm());
            alert.setMessageText(ns_string!("Are you sure you want to delete the fixture?"));
            alert.addButtonWithTitle(ns_string!("OK"));
            alert.addButtonWithTitle(ns_string!("Cancel"));
            report("asked");
            let answered = RcBlock::new(|answer: isize| report(if answer == NSAlertFirstButtonReturn { "agreed" } else { "cancelled" }));
            if let Some(window) = self.ivars().window.get() {
                alert.beginSheetModalForWindow_completionHandler(window, Some(&answered));
            }
        }
    }

    unsafe impl NSObjectProtocol for Fixture {}

    unsafe impl NSControlTextEditingDelegate for Fixture {
        #[unsafe(method(controlTextDidChange:))]
        fn text_changed(&self, _notification: &NSNotification) {
            if let Some(field) = self.ivars().field.get() {
                report(&format!("text {}", field.stringValue()));
            }
        }
    }

    unsafe impl NSTextFieldDelegate for Fixture {}

    unsafe impl NSApplicationDelegate for Fixture {
        #[unsafe(method(applicationDidFinishLaunching:))]
        fn launched(&self, _notification: &NSNotification) {
            self.show();
        }
    }
);

impl Fixture {
    fn show(&self) {
        let (mtm, state) = (self.mtm(), self.ivars());
        let screens = NSScreen::screens(mtm);
        let wanted = if state.second && screens.count() > 1 { 1 } else { 0 };
        let screen = screens.objectAtIndex(wanted).frame();
        let size = NSSize::new(400., 260.);
        let area = NSRect::new(NSPoint::new(mid_x(screen) - 200., mid_y(screen) - 130.), size);
        let style = NSWindowStyleMask::Titled;
        let window = unsafe {
            NSWindow::initWithContentRect_styleMask_backing_defer(NSWindow::alloc(mtm), area, style, NSBackingStoreType::Buffered, false)
        };
        unsafe { window.setReleasedWhenClosed(false) };
        window.setTitle(ns_string!("TooLazy fixture"));
        if state.canvas {
            let canvas: Retained<Canvas> = unsafe { msg_send![Canvas::alloc(mtm), initWithFrame: NSRect::new(NSPoint::ZERO, size)] };
            window.setContentView(Some(&canvas));
        } else {
            let field = NSTextField::textFieldWithString(&NSString::new(), mtm);
            field.setPlaceholderString(Some(ns_string!("Name")));
            unsafe { field.setDelegate(Some(ProtocolObject::from_ref(self))) };
            field.widthAnchor().constraintEqualToConstant(260.).setActive(true);
            let button = |title: &str, action| unsafe {
                NSButton::buttonWithTitle_target_action(&NSString::from_str(title), Some(self), Some(action), mtm)
            };
            let (plain, delete, ask) =
                (button("Plain", sel!(plainPressed:)), button("Delete", sel!(deletePressed:)), button("Ask", sel!(askPressed:)));
            let label = |text: &str| NSTextField::labelWithString(&NSString::from_str(text), mtm);
            let form = stack(mtm, &[&field, &plain, &delete, &ask, &label("Some text"), &label("More text")], true, 8.);
            form.setEdgeInsets(insets(20., 20., 20., 20.));
            window.setContentView(Some(&form));
            window.setContentSize(size);
            window.setInitialFirstResponder(Some(&field));
            let _ = state.field.set(field);
        }
        let _ = state.window.set(window.clone());
        window.makeKeyAndOrderFront(None);
        #[allow(deprecated)]
        NSApplication::sharedApplication(mtm).activateIgnoringOtherApps(true);
        report("ready");
    }
}

/// Shows a window and never returns. A form has a text field and buttons; a canvas draws
/// its own interface, which accessibility can't see. Call it on the main thread.
#[no_mangle]
pub unsafe extern "C" fn fixture_run(kind: *const c_char, second_display: i32) {
    let mtm = MainThreadMarker::new().expect("fixture_run is for the main thread");
    autoreleasepool(|_| {
        let app = NSApplication::sharedApplication(mtm);
        app.setActivationPolicy(NSApplicationActivationPolicy::Regular);
        let state = State { canvas: text(kind) == "canvas", second: second_display != 0, window: OnceCell::new(), field: OnceCell::new() };
        let fixture = Fixture::alloc(mtm).set_ivars(state);
        let fixture: Retained<Fixture> = msg_send![super(fixture), init];
        app.setDelegate(Some(ProtocolObject::from_ref(&*fixture)));
        app.run();
    })
}
