//! Questions in a window of their own, which take the focus and give it back after.
use crate::{given, on_main, text};
use objc2::rc::Retained;
use objc2::{msg_send, sel, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{
    NSAccessibility, NSAlert, NSAlertFirstButtonReturn, NSApplication, NSApplicationActivationOptions, NSComboBox, NSMenu,
    NSSecureTextField, NSTextField, NSWorkspace,
};
use objc2_foundation::{NSArray, NSPoint, NSRect, NSSize, NSString, NSUserDefaults};
use std::ffi::c_char;
use std::ptr::null_mut;

/// Runs a question. It needs the focus, and gives it back after, because tasks are about
/// the app the person was using.
pub fn ask_with_focus<R>(mtm: MainThreadMarker, ask: impl FnOnce() -> R) -> R {
    let previous = NSWorkspace::sharedWorkspace().frontmostApplication();
    #[allow(deprecated)]
    NSApplication::sharedApplication(mtm).activateIgnoringOtherApps(true);
    let answer = ask();
    if let Some(previous) = previous {
        previous.activateWithOptions(NSApplicationActivationOptions::empty());
    }
    answer
}

pub struct Ask(Retained<NSAlert>);
impl Ask {
    pub fn new(mtm: MainThreadMarker, title: &str, detail: &str, buttons: &[&str]) -> Ask {
        let alert = NSAlert::new(mtm);
        alert.setMessageText(&NSString::from_str(title));
        alert.setInformativeText(&NSString::from_str(detail));
        for button in buttons {
            alert.addButtonWithTitle(&NSString::from_str(button));
        }
        Ask(alert)
    }
    /// Adds a field to fill in.
    pub fn put(&self, field: &NSTextField) {
        self.0.setAccessoryView(Some(field));
        self.0.window().setInitialFirstResponder(Some(field));
    }
    /// Asks, and returns whether they chose the first button.
    pub fn first(&self) -> bool {
        self.0.runModal() == NSAlertFirstButtonReturn
    }
}

fn wide(height: f64) -> NSRect {
    NSRect::new(NSPoint::new(0., 0.), NSSize::new(340., height))
}

/// A field to type in, with suggestions to pick from.
fn combo(mtm: MainThreadMarker, suggestions: &[Retained<NSString>], first: &str) -> Retained<NSComboBox> {
    let field: Retained<NSComboBox> = unsafe { msg_send![NSComboBox::alloc(mtm), initWithFrame: wide(26.)] };
    let suggestions = NSArray::from_retained_slice(suggestions);
    unsafe { field.addItemsWithObjectValues(suggestions.cast_unchecked()) };
    field.setStringValue(&NSString::from_str(first));
    field
}

fn lines(text: &str) -> Vec<Retained<NSString>> {
    text.split('\n').filter(|_| !text.is_empty()).map(NSString::from_str).collect()
}

fn fill_in(mtm: MainThreadMarker, title: &str, detail: &str, field: &NSTextField, button: &str) -> *mut c_char {
    field.setAccessibilityLabel(Some(&NSString::from_str(title)));
    let ask = Ask::new(mtm, title, detail, &[button, "Cancel"]);
    ask.put(field);
    let answered = ask_with_focus(mtm, || ask.first());
    let text = field.stringValue().to_string();
    match text.trim() {
        text if answered && !text.is_empty() => given(text),
        _ => null_mut(),
    }
}

/// Has the person type or pick a text. suggestions are lines. NULL if they'd rather not,
/// else the caller frees it.
#[no_mangle]
pub unsafe extern "C" fn tl_ask(
    title: *const c_char,
    detail: *const c_char,
    suggestions: *const c_char,
    first: *const c_char,
    button: *const c_char,
) -> *mut c_char {
    on_main(|mtm| {
        let field = combo(mtm, &lines(text(suggestions)), text(first));
        fill_in(mtm, text(title), text(detail), &field, text(button))
    })
}

/// Like tl_ask, without showing what's typed.
#[no_mangle]
pub unsafe extern "C" fn tl_ask_secret(title: *const c_char, detail: *const c_char, button: *const c_char) -> *mut c_char {
    on_main(|mtm| {
        let field: Retained<NSSecureTextField> = msg_send![NSSecureTextField::alloc(mtm), initWithFrame: wide(24.)];
        let answer = fill_in(mtm, text(title), text(detail), &field, text(button));
        field.setStringValue(&NSString::new());
        answer
    })
}

/// 1 if the person agrees.
#[no_mangle]
pub unsafe extern "C" fn tl_confirm(title: *const c_char, detail: *const c_char, button: *const c_char) -> i32 {
    on_main(|mtm| {
        let ask = Ask::new(mtm, text(title), text(detail), &[text(button), "Cancel"]);
        ask_with_focus(mtm, || ask.first()) as i32
    })
}

#[no_mangle]
pub unsafe extern "C" fn tl_tell(title: *const c_char, detail: *const c_char) {
    on_main(|mtm| {
        let ask = Ask::new(mtm, text(title), text(detail), &[]);
        ask_with_focus(mtm, || ask.first());
    })
}

/// Lets Command-V and the like work in the questions.
#[no_mangle]
pub extern "C" fn tl_edit_menu() {
    on_main(|mtm| unsafe {
        let none = NSString::new();
        let edit = NSMenu::initWithTitle(NSMenu::alloc(mtm), &NSString::from_str("Edit"));
        for (title, action, key) in
            [("Cut", sel!(cut:), "x"), ("Copy", sel!(copy:), "c"), ("Paste", sel!(paste:), "v"), ("Select All", sel!(selectAll:), "a")]
        {
            edit.addItemWithTitle_action_keyEquivalent(&NSString::from_str(title), Some(action), &NSString::from_str(key));
        }
        let bar = NSMenu::new(mtm);
        bar.addItemWithTitle_action_keyEquivalent(&none, None, &none); // the app's own menu
        bar.addItemWithTitle_action_keyEquivalent(&NSString::from_str("Edit"), None, &none).setSubmenu(Some(&edit));
        NSApplication::sharedApplication(mtm).setMainMenu(Some(&bar));
    })
}

const MODEL: &str = "model";

#[no_mangle]
pub unsafe extern "C" fn tl_remember_model(model: *const c_char) {
    objc2::rc::autoreleasepool(|_| remember(text(model)))
}

fn remember(model: &str) {
    let model = NSString::from_str(model);
    unsafe { NSUserDefaults::standardUserDefaults().setObject_forKey(Some(&model), &NSString::from_str(MODEL)) };
}

/// Has the person choose a model of a server, and remembers it. models are lines, and
/// current is the one in use, or "". NULL if they'd rather not, else the caller frees it.
#[no_mangle]
pub unsafe extern "C" fn tl_choose_model(host: *const c_char, models: *const c_char, current: *const c_char) -> *mut c_char {
    on_main(|mtm| {
        let (server, current) = (text(host), text(current));
        let names = lines(text(models));
        let detail = if names.is_empty() {
            format!("No models listed by {server}. Check that the server is running, or type a model ID.")
        } else {
            format!("Choose a model from {server} or type a model ID. Desktop actions require tool calling.")
        };
        let field = combo(mtm, &names, "");
        field.setPlaceholderString(Some(&NSString::from_str("Model ID")));
        field.setAccessibilityLabel(Some(&NSString::from_str("Model ID")));
        // The one in use, else the last one chosen, else the profile made for TooLazy (see
        // scripts/Modelfile).
        let last = || NSUserDefaults::standardUserDefaults().stringForKey(&NSString::from_str(MODEL));
        let wanted = if current.is_empty() { last() } else { Some(NSString::from_str(current)) };
        let first = wanted.filter(|wanted| names.contains(wanted));
        let first = first.or_else(|| names.iter().find(|name| name.to_string().starts_with("toolazy-")).cloned());
        if let Some(first) = first.or_else(|| names.first().cloned()) {
            field.selectItemWithObjectValue(Some(&first));
            field.setStringValue(&first);
        }
        let ask = Ask::new(mtm, "Choose a model for TooLazy", &detail, &[if current.is_empty() { "Run" } else { "Switch" }, "Cancel"]);
        ask.put(&field);
        ask_with_focus(mtm, || {
            while ask.first() {
                let model = field.stringValue().to_string();
                if !model.trim().is_empty() {
                    remember(model.trim());
                    return given(model.trim());
                }
                ask.0.setInformativeText(&NSString::from_str("Choose a model or enter a model ID to continue."));
            }
            null_mut()
        })
    })
}
