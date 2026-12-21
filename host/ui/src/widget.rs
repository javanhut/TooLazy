//! The widget: a small sloth that hangs at the top of the screen, shows what the AI is
//! doing, and takes the person's orders. What the AI says appears near it. Clicking it, or
//! its microphone, turns listening on or off. It never takes the focus from the app being
//! used, except for its text field while somebody types there.
use crate::menu::{choose, MICROPHONE, PAUSE, RESUME, SAY, STOP};
use crate::sloth::{self, ACTING, ASLEEP, PAUSED};
use crate::window::{bare, undress};
use crate::{first_screen, max_x, max_y, mid_x, mid_y, on_main, put, shade, text, top};
use block2::RcBlock;
use objc2::rc::Retained;
use objc2::runtime::{AnyObject, ProtocolObject, Sel};
use objc2::{define_class, msg_send, sel, AnyThread, DefinedClass, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::*;
use objc2_core_foundation::CFString;
use objc2_core_graphics::{CGBitmapContextCreate, CGColorSpace, CGContext, CGImageAlphaInfo};
use objc2_foundation::{ns_string, NSObjectProtocol, NSPoint, NSRect, NSRunLoop, NSRunLoopCommonModes, NSSize, NSString, NSTimer};
use std::cell::{Cell, OnceCell, RefCell};
use std::ffi::{c_char, c_void};
use std::ptr::NonNull;
use std::rc::Rc;
use std::sync::atomic::{AtomicBool, Ordering::SeqCst};

const AVATAR: f64 = 96.;
const BUTTON: f64 = 26.;
const GAP: f64 = 3.;
const WIDTH: f64 = 120.;
const HEIGHT: f64 = 130.;
const CAPTION: NSSize = NSSize::new(640., 420.);

extern "C" {
    static kCGColorSpaceSRGB: &'static CFString;
}

fn area(x: f64, y: f64, w: f64, h: f64) -> NSRect {
    NSRect::new(NSPoint::new(x, y), NSSize::new(w, h))
}
fn wider(area: NSRect, by: f64) -> NSRect {
    self::area(area.origin.x - by, area.origin.y - by, area.size.width + 2. * by, area.size.height + 2. * by)
}
fn touch(a: NSRect, b: NSRect) -> bool {
    a.origin.x < max_x(b) && b.origin.x < max_x(a) && a.origin.y < max_y(b) && b.origin.y < max_y(a)
}

define_class!(
    // Lit is on, as when the microphone is.
    #[unsafe(super(NSButton))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyRoundButton"]
    #[ivars = Cell<bool>]
    struct RoundButton;

    impl RoundButton {
        #[unsafe(method(acceptsFirstMouse:))]
        fn accepts_first_mouse(&self, _event: Option<&NSEvent>) -> bool {
            true
        }
        #[unsafe(method(drawRect:))]
        fn draw_rect(&self, _dirty: NSRect) {
            self.draw();
        }
    }
);

impl RoundButton {
    fn draw(&self) {
        let circle = wider(self.bounds(), -1.);
        if self.ivars().get() {
            shade(0xD93A3F).setFill();
        } else {
            NSColor::blackColor().colorWithAlphaComponent(if self.isHighlighted() { 0.95 } else { 0.78 }).setFill();
        }
        NSBezierPath::bezierPathWithOvalInRect(circle).fill();
        if let Some(image) = self.image() {
            let size = image.size();
            let place = area(mid_x(circle) - size.width / 2., mid_y(circle) - size.height / 2., size.width, size.height);
            unsafe {
                image.drawInRect_fromRect_operation_fraction_respectFlipped_hints(
                    place,
                    NSRect::ZERO,
                    NSCompositingOperation::SourceOver,
                    1.,
                    true,
                    None,
                )
            };
        }
        let focused = self.window().is_some_and(|window| {
            let first = window.firstResponder();
            window.isKeyWindow() && first.is_some_and(|first| std::ptr::addr_eq(&*first, self))
        });
        if focused {
            NSColor::keyboardFocusIndicatorColor().setStroke();
            NSBezierPath::bezierPathWithOvalInRect(circle).stroke();
        }
    }
}

fn symbol(name: &str) -> Option<Retained<NSImage>> {
    let look = NSImageSymbolConfiguration::configurationWithPointSize_weight(12., unsafe { NSFontWeightSemibold });
    let white = NSImageSymbolConfiguration::configurationWithHierarchicalColor(&NSColor::whiteColor());
    let look = look.configurationByApplyingConfiguration(&white);
    NSImage::imageWithSystemSymbolName_accessibilityDescription(&NSString::from_str(name), None)?.imageWithSymbolConfiguration(&look)
}

struct Buttons {
    ask: Retained<RoundButton>,
    microphone: Retained<RoundButton>,
    pause: Retained<RoundButton>,
    stop: Retained<RoundButton>,
}

#[derive(Default)]
struct Look {
    mood: Cell<i32>,
    level: Cell<f64>,
    time: Cell<f64>,
    can_listen: Cell<bool>,
    can_ask: Cell<bool>,
    hovering: Cell<bool>,
    working: Cell<bool>,
    paused: Cell<bool>,
    dragged: Cell<bool>,
    grabbed: Cell<NSPoint>,
    caption: RefCell<String>,
    buttons: OnceCell<Buttons>,
}

#[repr(C)]
pub struct State {
    mood: i32,
    /// On.
    microphone: i32,
    /// There is a task to pause or stop.
    working: i32,
    paused: i32,
    /// How loud the person is, from 0 to 1.
    level: f64,
    caption: *const c_char,
}

define_class!(
    #[unsafe(super(NSView))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyWidget"]
    #[ivars = Look]
    struct Widget;

    impl Widget {
        #[unsafe(method(isFlipped))]
        fn is_flipped(&self) -> bool {
            true
        }
        #[unsafe(method(acceptsFirstMouse:))]
        fn accepts_first_mouse(&self, _event: Option<&NSEvent>) -> bool {
            true
        }
        #[unsafe(method(drawRect:))]
        fn draw_rect(&self, _dirty: NSRect) {
            self.draw();
        }

        #[unsafe(method(listen:))]
        fn listen(&self, _sender: Option<&AnyObject>) {
            choose(MICROPHONE, "");
        }
        #[unsafe(method(hold:))]
        fn hold(&self, _sender: Option<&AnyObject>) {
            choose(if self.ivars().paused.get() { RESUME } else { PAUSE }, "");
        }
        #[unsafe(method(halt:))]
        fn halt(&self, _sender: Option<&AnyObject>) {
            choose(STOP, "");
        }
        #[unsafe(method(hide:))]
        fn hide(&self, _sender: Option<&AnyObject>) {
            tl_widget_show(0);
        }
        #[unsafe(method(type:))]
        fn type_(&self, _sender: Option<&AnyObject>) {
            let Some(ui) = ui() else { return };
            if ui.ask.isVisible() {
                ui.ask.orderOut(None);
                return;
            }
            ui.ask_field.setStringValue(&NSString::new());
            ui.place_around();
            ui.ask.makeKeyAndOrderFront(None);
            ui.ask.makeFirstResponder(Some(&ui.ask_field));
        }

        #[unsafe(method_id(menuForEvent:))]
        fn menu_for_event(&self, _event: &NSEvent) -> Option<Retained<NSMenu>> {
            let menu = NSMenu::new(self.mtm());
            unsafe {
                let item = menu.addItemWithTitle_action_keyEquivalent(ns_string!("Hide Widget"), Some(sel!(hide:)), &NSString::new());
                item.setTarget(Some(self));
            }
            Some(menu)
        }

        // A click on the sloth is a click on its microphone; a drag moves it.
        #[unsafe(method(mouseDown:))]
        fn mouse_down(&self, event: &NSEvent) {
            self.ivars().grabbed.set(event.locationInWindow());
            self.ivars().dragged.set(false);
        }
        #[unsafe(method(mouseDragged:))]
        fn mouse_dragged(&self, _event: &NSEvent) {
            let (Some(ui), Some(window)) = (ui(), self.window()) else { return };
            let (at, grabbed, now) = (NSEvent::mouseLocation(), self.ivars().grabbed.get(), window.frame().origin);
            let origin = NSPoint::new(at.x - grabbed.x, at.y - grabbed.y);
            if !self.ivars().dragged.get() && (origin.x - now.x).hypot(origin.y - now.y) < 4. {
                return;
            }
            self.ivars().dragged.set(true);
            window.setFrameOrigin(origin);
            ui.place_around();
        }
        #[unsafe(method(mouseUp:))]
        fn mouse_up(&self, _event: &NSEvent) {
            if !self.ivars().dragged.get() && self.ivars().can_listen.get() {
                choose(MICROPHONE, "");
            }
        }

        #[unsafe(method(updateTrackingAreas))]
        fn update_tracking_areas(&self) {
            unsafe {
                let _: () = msg_send![super(self), updateTrackingAreas];
                for old in self.trackingAreas().to_vec() {
                    self.removeTrackingArea(&old);
                }
                let options = NSTrackingAreaOptions::MouseEnteredAndExited | NSTrackingAreaOptions::ActiveAlways;
                let area = NSTrackingArea::initWithRect_options_owner_userInfo(NSTrackingArea::alloc(), self.bounds(), options, Some(self), None);
                self.addTrackingArea(&area);
            }
        }
        #[unsafe(method(mouseEntered:))]
        fn mouse_entered(&self, _event: &NSEvent) {
            self.ivars().hovering.set(true);
            self.arrange();
        }
        #[unsafe(method(mouseExited:))]
        fn mouse_exited(&self, _event: &NSEvent) {
            self.ivars().hovering.set(false);
            self.arrange();
        }

        // For people who can't see it.
        #[unsafe(method(isAccessibilityElement))]
        fn is_accessibility_element(&self) -> bool {
            true
        }
        #[unsafe(method_id(accessibilityRole))]
        fn accessibility_role(&self) -> Option<Retained<NSString>> {
            Some(NSString::from_str(&unsafe { NSAccessibilityGroupRole }.to_string()))
        }
        #[unsafe(method_id(accessibilityLabel))]
        fn accessibility_label(&self) -> Option<Retained<NSString>> {
            Some(NSString::from_str(&format!("TooLazy, {}", sloth::mood_name(self.ivars().mood.get()))))
        }
        #[unsafe(method_id(accessibilityValue))]
        fn accessibility_value(&self) -> Option<Retained<AnyObject>> {
            Some(NSString::from_str(&self.ivars().caption.borrow()).into())
        }
    }

    unsafe impl NSObjectProtocol for Widget {}

    unsafe impl NSControlTextEditingDelegate for Widget {
        #[unsafe(method(control:textView:doCommandBySelector:))]
        fn command(&self, _control: &NSControl, _view: &NSTextView, command: Sel) -> bool {
            typed(command)
        }
    }

    unsafe impl NSTextFieldDelegate for Widget {}
);

impl Widget {
    fn new(mtm: MainThreadMarker) -> Retained<Widget> {
        let widget = Widget::alloc(mtm).set_ivars(Look::default());
        let widget: Retained<Widget> = unsafe { msg_send![super(widget), initWithFrame: area(0., 0., WIDTH, HEIGHT)] };
        let button = |name: &str, label: &str, action: Sel| {
            let button = RoundButton::alloc(mtm).set_ivars(Cell::new(false));
            let button: Retained<RoundButton> = unsafe { msg_send![super(button), initWithFrame: area(0., AVATAR + 4., BUTTON, BUTTON)] };
            button.setBordered(false);
            button.setTitle(&NSString::new());
            button.setImage(symbol(name).as_deref());
            unsafe {
                button.setTarget(Some(&widget));
                button.setAction(Some(action));
            }
            name_button(&button, label, label);
            widget.addSubview(&button);
            button
        };
        let _ = widget.ivars().buttons.set(Buttons {
            microphone: button("mic.fill", "Listen", sel!(listen:)),
            ask: button("keyboard", "Type a request", sel!(type:)),
            pause: button("pause.fill", "Pause", sel!(hold:)),
            stop: button("stop.fill", "Stop", sel!(halt:)),
        });
        widget
    }

    fn buttons(&self) -> &Buttons {
        self.ivars().buttons.get().expect("made with the widget")
    }

    /// Only what's useful now is shown, so it stays small.
    fn arrange(&self) {
        let (look, buttons) = (self.ivars(), self.buttons());
        let shown = [
            (&buttons.ask, look.can_ask.get() && look.hovering.get()),
            (&buttons.microphone, look.can_listen.get()),
            (&buttons.pause, look.working.get() || look.paused.get() || look.hovering.get()),
            (&buttons.stop, look.working.get()),
        ];
        let count = shown.iter().filter(|(_, shown)| *shown).count() as f64;
        let mut x = (WIDTH - count * BUTTON - (count - 1.) * GAP) / 2.;
        for (button, shown) in shown {
            button.setHidden(!shown);
            if shown {
                button.setFrameOrigin(NSPoint::new(x, AVATAR + 4.));
                x += BUTTON + GAP;
            }
        }
        self.setNeedsDisplay(true);
    }

    unsafe fn apply(&self, state: &State) {
        let (look, buttons) = (self.ivars(), self.buttons());
        look.mood.set(state.mood);
        look.level.set(state.level);
        look.working.set(state.working != 0);
        look.caption.replace(text(state.caption).into());
        let on = state.microphone != 0;
        let microphone = &buttons.microphone;
        if microphone.ivars().replace(on) != on || microphone.accessibilityValue().is_none() {
            let (label, tip) = if on {
                ("Stop listening", "Listening. Click to turn the microphone off.")
            } else {
                ("Listen", "Click and say what to do")
            };
            name_button(microphone, label, tip);
            microphone.setAccessibilityValue(Some(&NSString::from_str(if on { "on" } else { "off" })));
            NSView::setNeedsDisplay(microphone, true);
        }
        let paused = state.paused != 0;
        if look.paused.replace(paused) != paused {
            let (name, image) = if paused { ("Resume", "play.fill") } else { ("Pause", "pause.fill") };
            buttons.pause.setImage(symbol(image).as_deref());
            name_button(&buttons.pause, name, name);
        }
        self.arrange();
    }

    fn draw(&self) {
        let look = self.ivars();
        sloth::turned((WIDTH - AVATAR) / 2., 0., 0., || sloth::draw(look.mood.get(), look.level.get(), look.time.get()));
    }
}

/// Handles Return and Escape in the text field, and returns whether it was one of them.
fn typed(command: Sel) -> bool {
    let Some(ui) = ui() else { return false };
    let send = command == sel!(insertNewline:);
    if !send && command != sel!(cancelOperation:) {
        return false;
    }
    let text = ui.ask_field.stringValue().to_string();
    ui.ask.orderOut(None);
    if send && !text.is_empty() {
        choose(SAY, &text);
    }
    true
}

fn name_button(button: &NSButton, label: &str, tip: &str) {
    button.setAccessibilityLabel(Some(&NSString::from_str(label)));
    button.setToolTip(Some(&NSString::from_str(tip)));
}

define_class!(
    // A panel that can take typing without bringing our app to the front.
    #[unsafe(super(NSPanel))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyKeyPanel"]
    struct KeyPanel;

    impl KeyPanel {
        #[unsafe(method(canBecomeKeyWindow))]
        fn can_become_key_window(&self) -> bool {
            true
        }
    }
);

fn key_panel(mtm: MainThreadMarker, area: NSRect, title: &NSString) -> Retained<KeyPanel> {
    let style = NSWindowStyleMask::Borderless | NSWindowStyleMask::NonactivatingPanel;
    let backing = NSBackingStoreType::Buffered;
    let panel: Retained<KeyPanel> =
        unsafe { msg_send![KeyPanel::alloc(mtm), initWithContentRect: area, styleMask: style, backing: backing, defer: true] };
    undress(&panel);
    panel.setLevel(NSStatusWindowLevel);
    panel.setTitle(title);
    panel
}

/// How captions look, as the person asked for: see tl_caption_style.
struct Style {
    font: String,
    size: f64,
    ink: i32,
    paper: i32,
}

struct Ui {
    mtm: MainThreadMarker,
    widget: Retained<Widget>,
    panel: Retained<KeyPanel>,
    caption_panel: Retained<NSPanel>,
    bubble: Retained<NSView>,
    caption: Retained<NSTextField>,
    /// Whether the caption is at the bottom of the screen, out of the AI's way.
    caption_low: Cell<bool>,
    ask: Retained<KeyPanel>,
    ask_field: Retained<NSTextField>,
    /// What moves the sloth, and how often in seconds.
    animation: RefCell<Option<(Retained<NSTimer>, f64)>>,
}

/// Whether the person wants to see the widget.
static WANTED: AtomicBool = AtomicBool::new(false);
thread_local! {
    static UI: RefCell<Option<Rc<Ui>>> = const { RefCell::new(None) };
    static STYLE: RefCell<Style> = const { RefCell::new(Style { font: String::new(), size: 21., ink: 0xFFFFFF, paper: 0 }) };
}
fn ui() -> Option<Rc<Ui>> {
    UI.with_borrow(Clone::clone)
}

/// The font for captions at a size, or None if there's no such font.
fn caption_font(name: &str, size: f64) -> Option<Retained<NSFont>> {
    let medium = unsafe { NSFontWeightMedium };
    let system = NSFont::systemFontOfSize_weight(size, medium);
    let design = match name {
        "" | "system" => return Some(system),
        "mono" => return Some(NSFont::monospacedSystemFontOfSize_weight(size, medium)),
        "serif" => unsafe { NSFontDescriptorSystemDesignSerif },
        "rounded" => unsafe { NSFontDescriptorSystemDesignRounded },
        _ => {
            let name = NSString::from_str(name);
            return NSFont::fontWithName_size(&name, size).or_else(|| {
                let mtm = MainThreadMarker::new()?;
                NSFontManager::sharedFontManager(mtm).fontWithFamily_traits_weight_size(&name, NSFontTraitMask::empty(), 6, size)
            });
        }
    };
    let designed = system.fontDescriptor().fontDescriptorWithDesign(design);
    Some(designed.and_then(|designed| NSFont::fontWithDescriptor_size(&designed, size)).unwrap_or(system))
}

impl Ui {
    fn new(mtm: MainThreadMarker) -> Ui {
        let screen = first_screen(mtm).map_or(NSRect::ZERO, |screen| screen.visibleFrame());
        let widget = Widget::new(mtm);
        let place = area((mid_x(screen) - WIDTH / 2.).round(), max_y(screen) - HEIGHT - 4., WIDTH, HEIGHT);
        let panel = key_panel(mtm, place, ns_string!("TooLazy"));
        panel.setBecomesKeyOnlyIfNeeded(true);
        panel.setContentView(Some(&widget));

        let caption_panel = bare(mtm, area(0., 0., 280., 40.));
        caption_panel.setLevel(NSStatusWindowLevel);
        caption_panel.setIgnoresMouseEvents(true);
        caption_panel.setAccessibilityElement(false); // the sloth says the same
        let bubble = NSView::initWithFrame(NSView::alloc(mtm), area(0., 0., 280., 40.));
        bubble.setWantsLayer(true);
        let caption = NSTextField::wrappingLabelWithString(&NSString::new(), mtm);
        caption.setPreferredMaxLayoutWidth(CAPTION.width);
        caption.setSelectable(false);
        bubble.addSubview(&caption);
        caption_panel.setContentView(Some(&bubble));

        let ask = key_panel(mtm, area(0., 0., 280., 36.), ns_string!("Ask TooLazy"));
        let ask_field = NSTextField::initWithFrame(NSTextField::alloc(mtm), area(4., 4., 272., 28.));
        ask_field.setPlaceholderString(Some(ns_string!("What should I do?")));
        ask_field.setFont(Some(&NSFont::systemFontOfSize(14.)));
        ask_field.setBezelStyle(NSTextFieldBezelStyle::RoundedBezel);
        ask_field.setAccessibilityLabel(Some(ns_string!("What should TooLazy do?")));
        unsafe { ask_field.setDelegate(Some(ProtocolObject::from_ref(&*widget))) };
        let holder = NSView::initWithFrame(NSView::alloc(mtm), area(0., 0., 280., 36.));
        holder.addSubview(&ask_field);
        ask.setContentView(Some(&holder));

        let ui = Ui {
            mtm,
            widget,
            panel,
            caption_panel,
            bubble,
            caption,
            caption_low: Cell::new(false),
            ask,
            ask_field,
            animation: RefCell::default(),
        };
        ui.color_caption();
        ui
    }

    fn color_caption(&self) {
        STYLE.with_borrow(|style| {
            self.caption.setTextColor(Some(&shade(style.ink)));
            if let Some(layer) = self.bubble.layer() {
                layer.setBackgroundColor(Some(&shade(style.paper).CGColor()));
            }
        })
    }

    fn screen(&self) -> NSRect {
        self.panel.screen().or_else(|| first_screen(self.mtm)).map_or(NSRect::ZERO, |screen| screen.visibleFrame())
    }

    /// Puts the caption in the middle of the screen, near the top, and the text field at
    /// the sloth. Neither covers the sloth, or each other.
    fn place_around(&self) {
        let (sloth, screen) = (self.panel.frame(), self.screen());
        let low = self.caption_low.get();
        let mut caption = self.caption_panel.frame();
        caption.origin.x = (mid_x(screen) - caption.size.width / 2.).round();
        // At the bottom, it stays clear of the "AI in control" badge.
        caption.origin.y = if low { screen.origin.y + 80. } else { max_y(screen) - caption.size.height - 16. };
        if touch(caption, wider(sloth, 8.)) {
            caption.origin.y = if low { max_y(sloth) + 8. } else { sloth.origin.y - caption.size.height - 8. };
        }
        self.caption_panel.setFrameOrigin(caption.origin);

        let mut ask = self.ask.frame();
        ask.origin.x = (mid_x(sloth) - ask.size.width / 2.).round().min(max_x(screen) - ask.size.width).max(screen.origin.x);
        let above = sloth.origin.y - ask.size.height - 4. < screen.origin.y;
        ask.origin.y = if above { max_y(sloth) + 4. } else { sloth.origin.y - ask.size.height - 4. };
        if self.caption_panel.isVisible() && touch(ask, wider(caption, 4.)) {
            ask.origin.y = if above { max_y(caption) + 8. } else { caption.origin.y - ask.size.height - 8. };
        }
        self.ask.setFrameOrigin(ask.origin);
    }

    fn show_caption(&self) {
        let text = NSString::from_str(&self.widget.ivars().caption.borrow());
        if text.length() == 0 || !WANTED.load(SeqCst) {
            self.caption_panel.orderOut(None);
            self.caption_low.set(false);
            return;
        }
        if self.caption.stringValue() != text {
            self.caption.setStringValue(&text);
            // Large enough to read at a glance, unless there's a lot of it.
            let font = STYLE.with_borrow(|style| {
                let size = if text.length() > 240 { (style.size * 15. / 21.).round().max(12.) } else { style.size };
                caption_font(&style.font, size).or_else(|| caption_font("system", size))
            });
            self.caption.setFont(font.as_deref());
            let size = self.caption.cell().map_or(CAPTION, |cell| cell.cellSizeForBounds(NSRect::new(NSPoint::ZERO, CAPTION)));
            let (w, h) = (size.width.ceil(), size.height.ceil().min(CAPTION.height));
            self.caption.setFrame(area(22., 12., w, h));
            self.caption_panel.setContentSize(NSSize::new(w + 44., h + 24.));
            // A pill for one line, and a rounded box for more.
            if let Some(layer) = self.bubble.layer() {
                layer.setCornerRadius(((h + 24.) / 2.).min(25.));
            }
            self.caption_panel.invalidateShadow();
        }
        self.caption_panel.orderFrontRegardless();
        self.place_around();
    }

    /// Moves as much as there's something to show, and not at all for people who asked
    /// macOS for less motion.
    fn animate(&self) {
        let still = !WANTED.load(SeqCst) || NSWorkspace::sharedWorkspace().accessibilityDisplayShouldReduceMotion();
        let calm = matches!(self.widget.ivars().mood.get(), ASLEEP | PAUSED);
        let interval = match (still, calm) {
            (true, _) => None,
            (_, true) => Some(1. / 8.),
            _ => Some(1. / 24.),
        };
        if self.animation.borrow().as_ref().map(|(_, interval)| *interval) == interval {
            return;
        }
        if let Some((old, _)) = self.animation.take() {
            old.invalidate();
        }
        let Some(interval) = interval else { return };
        let widget = self.widget.clone();
        let tick = RcBlock::new(move |_: NonNull<NSTimer>| {
            let time = &widget.ivars().time;
            time.set(time.get() + interval);
            widget.setNeedsDisplayInRect(area(0., 0., WIDTH, AVATAR + 2.));
        });
        let timer = unsafe { NSTimer::timerWithTimeInterval_repeats_block(interval, true, &tick) };
        timer.setTolerance(interval / 4.);
        unsafe { NSRunLoop::mainRunLoop().addTimer_forMode(&timer, NSRunLoopCommonModes) };
        self.animation.replace(Some((timer, interval)));
    }
}

/// Shows the widget. can_listen adds the microphone, can_ask a place to type.
#[no_mangle]
pub unsafe extern "C" fn tl_widget_init(can_listen: i32, can_ask: i32) {
    let made = on_main(|mtm| {
        let (ui, made) = match ui() {
            Some(ui) => (ui, false),
            None => (Rc::new(Ui::new(mtm)), true),
        };
        ui.widget.ivars().can_listen.set(can_listen != 0);
        ui.widget.ivars().can_ask.set(can_ask != 0);
        if made {
            ui.widget.apply(&State { mood: ASLEEP, microphone: 0, working: 0, paused: 0, level: 0., caption: std::ptr::null() });
            UI.set(Some(ui));
        } else {
            ui.widget.arrange();
        }
        made
    });
    if made {
        tl_widget_show(1);
    }
}

/// Lets the person see it, or not.
#[no_mangle]
pub extern "C" fn tl_widget_show(visible: i32) {
    on_main(|_| {
        let Some(ui) = ui() else { return };
        WANTED.store(visible != 0, SeqCst);
        if visible != 0 {
            ui.panel.orderFrontRegardless();
        } else {
            ui.panel.orderOut(None);
            ui.ask.orderOut(None);
        }
        ui.show_caption();
        ui.animate();
    })
}

#[no_mangle]
pub extern "C" fn tl_widget_visible() -> i32 {
    WANTED.load(SeqCst) as i32
}

#[no_mangle]
pub unsafe extern "C" fn tl_widget_set(state: *const State) {
    on_main(|_| {
        let Some(ui) = ui() else { return };
        let before = ui.widget.ivars().mood.get();
        ui.widget.apply(&*state);
        // The AI's own typing must never end up in our text field.
        if (*state).mood == ACTING && ui.ask.isVisible() {
            ui.ask.orderOut(None);
        }
        ui.show_caption();
        ui.animate();
        if before != (*state).mood {
            NSAccessibilityPostNotification(&ui.widget, NSAccessibilityTitleChangedNotification);
        }
    })
}

/// Has captions use a font (system, rounded, serif, mono or an installed name), a size in
/// points, and colors as 0xRRGGBB, also the one on the screen now. 0 if the font can't be
/// used, and error says why.
#[no_mangle]
pub unsafe extern "C" fn tl_caption_style(
    font: *const c_char,
    size: f64,
    color: i32,
    background: i32,
    error: *mut c_char,
    capacity: i32,
) -> i32 {
    on_main(|_| {
        let name = text(font);
        let refuse = |reason: String| {
            put(error, capacity.max(0) as usize, &reason);
            0
        };
        let Some(chosen) = caption_font(name, size) else {
            return refuse(format!("No font named “{name}” is installed."));
        };
        // The top four bits are the kind of font, and 12 is symbols.
        if chosen.fontDescriptor().symbolicTraits().0 >> 28 == 12 {
            return refuse(format!("“{name}” is a font of symbols, not letters."));
        }
        STYLE.set(Style { font: name.into(), size, ink: color, paper: background });
        if let Some(ui) = ui() {
            ui.color_caption();
            ui.caption.setStringValue(&NSString::new()); // so the next showing lays it out afresh
            ui.show_caption();
        }
        1
    })
}

/// Moves the widget out of the way if it's at a point. 1 if it was.
#[no_mangle]
pub extern "C" fn tl_widget_avoid(x: f64, y: f64) -> i32 {
    if !WANTED.load(SeqCst) {
        return 0;
    }
    on_main(|mtm| {
        let Some(ui) = ui() else { return 0 };
        let y = top(mtm) - y;
        let covered = |panel: &NSPanel| {
            let area = wider(panel.frame(), 8.);
            panel.isVisible() && x >= area.origin.x && x < max_x(area) && y >= area.origin.y && y < max_y(area)
        };
        let mut moved = 0;
        if covered(&ui.panel) || covered(&ui.ask) {
            moved = 1;
            // To the other side of the same display.
            let screen = ui.screen();
            let mut origin = ui.panel.frame().origin;
            origin.x = if x > mid_x(screen) { screen.origin.x + 16. } else { max_x(screen) - WIDTH - 16. };
            ui.panel.setFrameOrigin(origin);
            ui.place_around();
        }
        // It stays in the middle, so it goes to the other end. That's checked last, because
        // it takes the sloth's place when that leaves.
        if covered(&ui.caption_panel) {
            moved = 1;
            ui.caption_low.set(!ui.caption_low.get());
            ui.place_around();
        }
        moved
    })
}

/// Draws the widget into a width x height RGBA image, time seconds into its animation. 1
/// on success. Needs no permission and shows nothing.
#[no_mangle]
pub unsafe extern "C" fn tl_widget_render(state: *const State, time: f64, width: i32, height: i32, dst: *mut u8) -> i32 {
    if state.is_null() || dst.is_null() || width <= 0 || height <= 0 {
        return 0;
    }
    on_main(|mtm| {
        let widget = Widget::new(mtm);
        // Buttons draw as they would in a window.
        let window = bare(mtm, widget.frame());
        window.setContentView(Some(&widget));
        let look = widget.ivars();
        look.can_listen.set(true);
        look.can_ask.set(true);
        look.hovering.set(true);
        look.time.set(time);
        widget.apply(&*state);

        let space = CGColorSpace::with_name(Some(kCGColorSpaceSRGB));
        let (w, h) = (width as usize, height as usize);
        let info = CGImageAlphaInfo::PremultipliedLast.0;
        let Some(context) = CGBitmapContextCreate(dst as *mut c_void, w, h, 8, w * 4, space.as_deref(), info) else { return 0 };
        CGContext::translate_ctm(Some(&context), 0., height as f64);
        CGContext::scale_ctm(Some(&context), width as f64 / WIDTH, -height as f64 / HEIGHT);
        NSGraphicsContext::saveGraphicsState_class();
        NSGraphicsContext::setCurrentContext(Some(&NSGraphicsContext::graphicsContextWithCGContext_flipped(&context, true)));
        widget.draw();
        let buttons = widget.buttons();
        for button in [&buttons.microphone, &buttons.ask, &buttons.pause, &buttons.stop] {
            if !button.isHidden() {
                let at = button.frame().origin;
                sloth::turned(at.x, at.y, 0., || button.draw());
            }
        }
        NSGraphicsContext::restoreGraphicsState_class();
        1
    })
}
