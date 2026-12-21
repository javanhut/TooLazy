//! The menu bar item: what the AI is doing, and the person's controls over it. And what
//! the person chose, there or at the sloth, for Go to collect.
use crate::ask::{ask_with_focus, Ask};
use crate::{ns, on_main, put, text};
use objc2::rc::Retained;
use objc2::runtime::{AnyObject, Sel};
use objc2::{define_class, msg_send, sel, MainThreadMarker, MainThreadOnly};
use objc2_app_kit::{
    NSControlStateValueOff, NSControlStateValueOn, NSMenu, NSMenuItem, NSStatusBar, NSStatusItem, NSTextField, NSVariableStatusItemLength,
};
use objc2_foundation::{NSObject, NSPoint, NSRect, NSSize, NSString};
use std::cell::RefCell;
use std::collections::VecDeque;
use std::ffi::c_char;
use std::sync::Mutex;

pub const PAUSE: i32 = 1;
pub const RESUME: i32 = 2;
pub const STOP: i32 = 3;
const ADD: i32 = 4;
const CLEAR: i32 = 5;
pub const MICROPHONE: i32 = 6;
pub const SAY: i32 = 7;
const MODEL: i32 = 8;
const NEWS: i32 = 9;
const CHECKING: i32 = 10;

/// What the person chose and Go hasn't collected yet. None until there's a menu.
static CHOSEN: Mutex<Option<VecDeque<(i32, String)>>> = Mutex::new(None);

/// Passes on something the person chose, to be collected with tl_status_poll.
pub fn choose(command: i32, text: &str) {
    if let Some(chosen) = CHOSEN.lock().unwrap().as_mut() {
        chosen.push_back((command, text.into()));
    }
}

define_class!(
    #[unsafe(super(NSObject))]
    #[thread_kind = MainThreadOnly]
    #[name = "TooLazyMenuTarget"]
    struct Target;

    impl Target {
        #[unsafe(method(choose:))]
        fn choose(&self, sender: &NSMenuItem) {
            choose(sender.tag() as i32, "");
        }

        #[unsafe(method(toggleWidget:))]
        fn toggle_widget(&self, _sender: Option<&AnyObject>) {
            crate::widget::tl_widget_show((crate::widget::tl_widget_visible() == 0) as i32);
        }

        // The same way out as from outside, which lets go of any button or key held down.
        #[unsafe(method(quit:))]
        fn quit(&self, _sender: Option<&AnyObject>) {
            unsafe { libc::kill(libc::getpid(), libc::SIGTERM) };
        }

        #[unsafe(method(addTask:))]
        fn add_task(&self, _sender: Option<&AnyObject>) {
            let mtm = self.mtm();
            let field = NSTextField::initWithFrame(NSTextField::alloc(mtm), NSRect::new(NSPoint::new(0., 0.), NSSize::new(320., 24.)));
            let ask = Ask::new(mtm, "What should I do next?", "It runs after the tasks already waiting.", &["Add Task", "Cancel"]);
            ask.put(&field);
            if ask_with_focus(mtm, || ask.first()) && field.stringValue().length() > 0 {
                choose(ADD, &field.stringValue().to_string());
            }
        }
    }
);

#[derive(Clone)]
struct Status {
    item: Retained<NSStatusItem>,
    menu: Retained<NSMenu>,
    target: Retained<Target>,
    can_queue: bool,
    can_switch: bool,
    // These stay while the rest of the menu is made anew. They're hidden until there's
    // something to say.
    latest: Retained<NSMenuItem>,
    checking: Retained<NSMenuItem>,
}

thread_local! {
    static STATUS: RefCell<Option<Status>> = const { RefCell::new(None) };
}

fn add(menu: &NSMenu, title: &str, action: Option<Sel>, target: Option<&Target>) -> Retained<NSMenuItem> {
    unsafe {
        let item = menu.addItemWithTitle_action_keyEquivalent(&NSString::from_str(title), action, &NSString::new());
        item.setTarget(target.map(|target| target as &AnyObject));
        item
    }
}

impl Status {
    fn line(&self, text: &str) {
        if !text.is_empty() {
            add(&self.menu, text, None, None).setEnabled(false);
        }
    }
    fn action(&self, title: &str, action: Sel) {
        add(&self.menu, title, Some(action), Some(&self.target));
    }
    fn choice(&self, title: &str, command: i32) {
        add(&self.menu, title, Some(sel!(choose:)), Some(&self.target)).setTag(command as isize);
    }
    fn version(&self) {
        self.menu.addItem(&self.latest);
        self.menu.addItem(&self.checking);
    }
}

/// Puts TooLazy in the menu bar. can_queue adds the task queue to the menu, and
/// can_switch the choice of another model.
#[no_mangle]
pub extern "C" fn tl_status_init(can_queue: i32, can_switch: i32) {
    on_main(|mtm| {
        if STATUS.with_borrow(Option::is_some) {
            return;
        }
        *CHOSEN.lock().unwrap() = Some(VecDeque::new());
        let target: Retained<Target> = unsafe { msg_send![Target::alloc(mtm), init] };
        let item = NSStatusBar::systemStatusBar().statusItemWithLength(NSVariableStatusItemLength);
        let menu = NSMenu::new(mtm);
        menu.setAutoenablesItems(false);
        item.setMenu(Some(&menu));
        let kept = |title: &str, command: i32| {
            let item = add(&menu, title, Some(sel!(choose:)), Some(&target));
            item.setTag(command as isize);
            item.setHidden(true);
            item
        };
        let (latest, checking) = (kept("", NEWS), kept("Check for Updates Daily", CHECKING));
        STATUS.set(Some(Status { item, menu, target, can_queue: can_queue != 0, can_switch: can_switch != 0, latest, checking }));
    })
}

/// symbol is the menu bar's text; state and task are the first lines of the menu.
#[no_mangle]
pub unsafe extern "C" fn tl_status_set(
    symbol: *const c_char,
    state: *const c_char,
    task: *const c_char,
    paused: i32,
    queue: *const *const c_char,
    count: i32,
) {
    on_main(|mtm| {
        let Some(status) = STATUS.with_borrow(Clone::clone) else { return };
        if let Some(button) = status.item.button(mtm) {
            button.setTitle(&ns(symbol));
        }
        let menu = &status.menu;
        let separate = || menu.addItem(&NSMenuItem::separatorItem(mtm));
        menu.removeAllItems();
        status.line(text(state));
        status.line(text(task));
        separate();
        if paused != 0 {
            status.choice("Resume", RESUME);
        } else {
            status.choice("Pause", PAUSE);
        }
        status.choice("Stop", STOP);
        let visible = crate::widget::tl_widget_visible() != 0;
        status.action(if visible { "Hide Widget" } else { "Show Widget" }, sel!(toggleWidget:));
        if !status.can_queue {
            status.version();
            return;
        }
        separate();
        for index in 0..count.max(0) as usize {
            status.line(&format!("{}. {}", index + 1, text(*queue.add(index))));
        }
        status.action("Add Task…", sel!(addTask:));
        if count > 0 {
            status.choice("Clear Waiting Tasks", CLEAR);
        }
        separate();
        if status.can_switch {
            status.choice("Switch Model…", MODEL);
        }
        status.version();
        status.action("Quit TooLazy", sel!(quit:));
    })
}

/// Offers a newer version in the menu, unless it's "", and says whether TooLazy checks for
/// them. Until the first call the menu has nothing about versions.
#[no_mangle]
pub unsafe extern "C" fn tl_status_version(latest: *const c_char, checking: i32) {
    on_main(|_: MainThreadMarker| {
        let Some(status) = STATUS.with_borrow(Clone::clone) else { return };
        let version = text(latest);
        status.latest.setTitle(&NSString::from_str(&format!("Version {version} Is Available…")));
        status.latest.setHidden(version.is_empty());
        status.checking.setState(if checking != 0 { NSControlStateValueOn } else { NSControlStateValueOff });
        status.checking.setHidden(false);
    })
}

/// The oldest choice the person made that hasn't been returned yet, or 0. out receives the
/// text for a task or something said.
#[no_mangle]
pub unsafe extern "C" fn tl_status_poll(out: *mut c_char, capacity: i32) -> i32 {
    let Some((command, text)) = CHOSEN.lock().unwrap().as_mut().and_then(VecDeque::pop_front) else { return 0 };
    put(out, capacity.max(0) as usize, &text);
    command
}
