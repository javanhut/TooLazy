//! Notes the person can drag and close, and the question before a risky step. None of it
//! takes the focus from the app being used.
use crate::guide::{floating, insets, stack};
use crate::{later_on_main, max_x, max_y, on_main, shade, text, top};
use objc2::rc::Retained;
use objc2::runtime::AnyObject;
use objc2::{define_class, msg_send, sel, DefinedClass, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{
    NSBeep, NSButton, NSColor, NSFont, NSFontWeightRegular, NSLayoutAttribute, NSPanel, NSScreen, NSScreenSaverWindowLevel, NSTextField,
};
use objc2_foundation::{ns_string, NSObject, NSString};
use std::cell::{Cell, RefCell};
use std::ffi::c_char;

/// Something to draw, in global points. Notes only use its place, label and style.
#[repr(C)]
pub struct Mark {
    kind: i32,
    x: f64,
    y: f64,
    w: f64,
    h: f64,
    label: *const c_char,
    /// Colors are #RRGGBB or transparent.
    color: *const c_char,
    fill: *const c_char,
    background: *const c_char,
    /// system, serif, mono or the name of an installed font.
    font: *const c_char,
    font_size: f64,
    stroke_width: f64,
    inside: i32,
}

fn ink(value: &str, otherwise: Retained<NSColor>) -> Retained<NSColor> {
    if value == "transparent" {
        return NSColor::clearColor();
    }
    match value.strip_prefix('#').filter(|digits| digits.len() == 6).and_then(|digits| i32::from_str_radix(digits, 16).ok()) {
        Some(rgb) => shade(rgb),
        None => otherwise,
    }
}

fn font(name: &str, size: f64) -> Retained<NSFont> {
    let size = if size == 0. { 14. } else { size };
    let regular = unsafe { NSFontWeightRegular };
    let named = match name {
        "mono" => return NSFont::monospacedSystemFontOfSize_weight(size, regular),
        "" | "system" => None,
        "serif" => Some("Georgia"),
        name => Some(name),
    };
    let named = named.and_then(|name| NSFont::fontWithName_size(&NSString::from_str(name), size));
    named.unwrap_or_else(|| NSFont::systemFontOfSize_weight(size, regular))
}

thread_local! {
    static NOTES: RefCell<Vec<Retained<NSPanel>>> = const { RefCell::new(Vec::new()) };
}

unsafe fn note(mtm: MainThreadMarker, note: &Mark) -> Retained<NSPanel> {
    let label = NSTextField::wrappingLabelWithString(&NSString::from_str(text(note.label)), mtm);
    label.setFont(Some(&font(text(note.font), note.font_size)));
    label.setTextColor(Some(&ink(text(note.color), NSColor::labelColor())));
    label.setPreferredMaxLayoutWidth(260.);
    let whole = stack(mtm, &[&label], false, 8.);
    whole.setEdgeInsets(insets(10., 12., 12., 12.));
    let panel = floating(mtm, "TooLazy note", whole.fittingSize(), true);
    panel.setBackgroundColor(Some(&ink(text(note.background), NSColor::windowBackgroundColor())));
    panel.setMovableByWindowBackground(true);
    panel.setContentView(Some(&whole));
    let mut frame = panel.frame();
    frame.origin.x = note.x;
    frame.origin.y = top(mtm) - note.y - frame.size.height;
    // Keep it on the display it was put on.
    let holds = |screen: &Retained<NSScreen>| {
        let area = screen.frame();
        let y = max_y(frame) - 1.;
        frame.origin.x >= area.origin.x && frame.origin.x < max_x(area) && y >= area.origin.y && y < max_y(area)
    };
    if let Some(area) = NSScreen::screens(mtm).iter().find(holds).map(|screen| screen.visibleFrame()) {
        frame.origin.x = frame.origin.x.min(max_x(area) - frame.size.width).max(area.origin.x);
        frame.origin.y = frame.origin.y.min(max_y(area) - frame.size.height).max(area.origin.y);
    }
    panel.setFrame_display(frame, false);
    panel.orderFrontRegardless();
    panel
}

/// Replaces the notes.
#[no_mangle]
pub unsafe extern "C" fn tl_notes_show(notes: *const Mark, count: i32) {
    on_main(|mtm| {
        for old in NOTES.take() {
            old.orderOut(None);
        }
        let notes = (0..count.max(0) as usize).map(|index| note(mtm, &*notes.add(index))).collect();
        NOTES.set(notes);
    })
}

/// How many notes are open.
#[no_mangle]
pub extern "C" fn tl_notes_count() -> i32 {
    on_main(|_| NOTES.with_borrow(|notes| notes.iter().filter(|note| note.isVisible()).count() as i32))
}

const WAITING: i32 = 0;
const ALLOWED: i32 = 1;
const DECLINED: i32 = 2;
const ALWAYS: i32 = 3;

define_class!(
    #[unsafe(super(NSObject))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyAnswer"]
    #[ivars = Cell<i32>]
    struct Answer;

    impl Answer {
        #[unsafe(method(allow:))]
        fn allow(&self, _sender: Option<&AnyObject>) {
            self.settle(ALLOWED);
        }
        #[unsafe(method(always:))]
        fn always(&self, _sender: Option<&AnyObject>) {
            self.settle(ALWAYS);
        }
        #[unsafe(method(deny:))]
        fn deny(&self, _sender: Option<&AnyObject>) {
            self.settle(DECLINED);
        }
    }
);

impl Answer {
    /// The first answer counts.
    fn settle(&self, answer: i32) {
        if self.ivars().get() == WAITING {
            self.ivars().set(answer);
        }
    }
}

thread_local! {
    static PROMPT: RefCell<Option<(Retained<NSPanel>, Retained<Answer>)>> = const { RefCell::new(None) };
}

/// Asks the person. Starts the prompt and returns at once; the click comes back through
/// tl_approve_poll, because blocking here would stop it arriving. always, unless NULL or
/// empty, is the title of a third button.
#[no_mangle]
pub unsafe extern "C" fn tl_approve_start(title: *const c_char, detail: *const c_char, always: *const c_char, timeout: f64) {
    on_main(|mtm| {
        tl_approve_cancel();
        let answer = Answer::alloc(mtm).set_ivars(Cell::new(WAITING));
        let answer: Retained<Answer> = msg_send![super(answer), init];

        let label = |words: *const c_char| {
            let label = NSTextField::wrappingLabelWithString(&NSString::from_str(text(words)), mtm);
            label.setPreferredMaxLayoutWidth(368.);
            label
        };
        let (title, detail) = (label(title), label(detail));
        title.setFont(Some(&NSFont::boldSystemFontOfSize(14.)));
        let button = |title: &NSString, action| NSButton::buttonWithTitle_target_action(title, Some(&answer), Some(action), mtm);
        let (deny, allow) = (button(ns_string!("Don’t Allow"), sel!(deny:)), button(ns_string!("Allow"), sel!(allow:)));
        let buttons = stack(mtm, &[&deny, &allow], false, 8.);
        let always = text(always);
        if !always.is_empty() {
            buttons.addArrangedSubview(&button(&NSString::from_str(always), sel!(always:)));
        }
        let whole = stack(mtm, &[&title, &detail, &buttons], true, 12.);
        whole.setAlignment(NSLayoutAttribute::Leading);
        whole.setEdgeInsets(insets(16., 16., 16., 16.));
        whole.widthAnchor().constraintEqualToConstant(400.).setActive(true);

        let size = whole.fittingSize();
        let prompt = floating(mtm, "TooLazy", size, false);
        prompt.setLevel(NSScreenSaverWindowLevel);
        prompt.setWorksWhenModal(true); // or adding a task would lock it
        prompt.setContentView(Some(&whole));
        prompt.setContentSize(size);
        prompt.center();
        prompt.orderFrontRegardless();
        NSBeep();
        PROMPT.set(Some((prompt, answer.clone())));
        // No answer means no.
        later_on_main(mtm, timeout, move |_| answer.settle(DECLINED));
    })
}

/// 0 waiting, 1 allowed, 2 declined or timed out, 3 the third button. Any answer closes
/// the prompt.
#[no_mangle]
pub extern "C" fn tl_approve_poll() -> i32 {
    on_main(|_| {
        let answer = PROMPT.with_borrow(|prompt| prompt.as_ref().map(|(_, answer)| answer.ivars().get()));
        if answer != Some(WAITING) {
            tl_approve_cancel();
        }
        answer.unwrap_or(DECLINED) // never started
    })
}

/// Closes the prompt without an answer.
#[no_mangle]
pub extern "C" fn tl_approve_cancel() {
    on_main(|_| {
        if let Some((prompt, _)) = PROMPT.take() {
            prompt.orderOut(None);
        }
    })
}
