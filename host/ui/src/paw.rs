//! The paw that points where the AI acts.
use crate::sloth::{curve, oval};
use crate::window::bare;
use crate::{later_on_main, mid_x, shade, soon_on_main, top};
use objc2::rc::Retained;
use objc2::runtime::AnyObject;
use objc2::{define_class, msg_send, DefinedClass, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{
    NSAccessibility, NSAnimationContext, NSBezierPath, NSColor, NSLineJoinStyle, NSPanel, NSScreenSaverWindowLevel, NSView, NSWorkspace,
};
use objc2_foundation::{NSPoint, NSRect, NSSize};
use std::cell::{Cell, RefCell};

const SIZE: f64 = 64.;
const GLIDE: f64 = 0.12;
/// It's a sign that the AI is using the pointer, so it goes soon after.
const STAYS: f64 = 3.;

define_class!(
    #[unsafe(super(NSView))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyPaw"]
    // How far a click's ring has spread, from 0 to 1.
    #[ivars = Cell<f64>]
    struct Paw;

    impl Paw {
        #[unsafe(method(isFlipped))]
        fn is_flipped(&self) -> bool {
            true
        }
        #[unsafe(method(drawRect:))]
        fn draw_rect(&self, _dirty: NSRect) {
            draw(mid_x(self.bounds()), self.ivars().get());
        }
    }
);

fn draw(middle: f64, ripple: f64) {
    let orange = shade(0xF08A24);
    if ripple > 0. && ripple < 1. {
        let size = 12. + ripple * 44.;
        let corner = NSPoint::new(middle - size / 2., middle - size / 2.);
        let ring = NSBezierPath::bezierPathWithOvalInRect(NSRect::new(corner, NSSize::new(size, size)));
        ring.setLineWidth(3.);
        orange.colorWithAlphaComponent(1. - ripple).setStroke();
        ring.stroke();
    }
    oval(middle, middle, 26., 26., &orange.colorWithAlphaComponent(0.28));
    // A high-contrast pointer. Its tip is the exact action target.
    let arrow = NSBezierPath::bezierPath();
    arrow.moveToPoint(NSPoint::new(middle, middle));
    for (x, y) in [(4., 23.), (10., 16.), (16., 27.), (22., 24.), (16., 13.), (25., 12.)] {
        arrow.lineToPoint(NSPoint::new(middle + x, middle + y));
    }
    arrow.closePath();
    arrow.setLineJoinStyle(NSLineJoinStyle::Round);
    for (width, color) in [(5., shade(0x2B1D16)), (3., NSColor::whiteColor())] {
        arrow.setLineWidth(width);
        color.setStroke();
        arrow.stroke();
    }
    orange.setFill();
    arrow.fill();
    oval(middle - 17., middle + 20., 17., 15., &shade(0xA58467));
    for claw in 0..3 {
        let claw = claw as f64;
        let at = |x: f64, y: f64| (middle - x - claw * 5., middle + y - claw);
        curve(at(11., 15.), at(9., 12.), at(8., 10.), at(8., 8.), 2.5, &shade(0x2B1D16));
    }
}

thread_local! {
    static SHOWN: RefCell<Option<(Retained<NSPanel>, Retained<Paw>)>> = const { RefCell::new(None) };
    static MOVES: Cell<usize> = const { Cell::new(0) };
}

fn shown(mtm: MainThreadMarker) -> (Retained<NSPanel>, Retained<Paw>) {
    if let Some(shown) = SHOWN.with_borrow(Clone::clone) {
        return shown;
    }
    let area = NSRect::new(NSPoint::new(0., 0.), NSSize::new(SIZE, SIZE));
    let paw = Paw::alloc(mtm).set_ivars(Cell::new(0.));
    let paw: Retained<Paw> = unsafe { msg_send![super(paw), initWithFrame: area] };
    let panel = bare(mtm, area);
    panel.setLevel(NSScreenSaverWindowLevel);
    panel.setIgnoresMouseEvents(true);
    panel.setAccessibilityElement(false);
    panel.setContentView(Some(&paw));
    SHOWN.set(Some((panel.clone(), paw.clone())));
    (panel, paw)
}

fn show(x: f64, y: f64, click: bool) {
    soon_on_main(move |mtm| {
        let (panel, paw) = shown(mtm);
        let area = NSRect::new(NSPoint::new(x - SIZE / 2., top(mtm) - y - SIZE / 2.), NSSize::new(SIZE, SIZE));
        // It glides, so the eye can follow. The real pointer doesn't wait for it.
        let glides = panel.isVisible() && !NSWorkspace::sharedWorkspace().accessibilityDisplayShouldReduceMotion();
        let glide = if glides { GLIDE } else { 0. };
        NSAnimationContext::beginGrouping();
        NSAnimationContext::currentContext().setDuration(glide);
        unsafe {
            let animator: Retained<AnyObject> = msg_send![&panel, animator];
            let _: () = msg_send![&animator, setFrame: area, display: true];
        }
        NSAnimationContext::endGrouping();
        panel.orderFrontRegardless();
        let move_ = MOVES.get() + 1;
        MOVES.set(move_);
        if click {
            for step in 1..=12 {
                let paw = paw.clone();
                later_on_main(mtm, glide + step as f64 * 0.025, move |_| {
                    paw.ivars().set(step as f64 / 12.);
                    paw.setNeedsDisplay(true);
                });
            }
        }
        later_on_main(mtm, STAYS, move |_| {
            if MOVES.get() == move_ {
                panel.orderOut(None);
            }
        });
    })
}

/// Draws the AI's companion to the pointer at a place. This and the next return at once.
#[no_mangle]
pub extern "C" fn tl_companion_move(x: f64, y: f64) {
    show(x, y, false)
}

/// Shows a click there too.
#[no_mangle]
pub extern "C" fn tl_companion_click(x: f64, y: f64) {
    show(x, y, true)
}

#[no_mangle]
pub extern "C" fn tl_companion_hide() {
    soon_on_main(|_| {
        if let Some((panel, _)) = SHOWN.with_borrow(Clone::clone) {
            panel.orderOut(None);
        }
    })
}
