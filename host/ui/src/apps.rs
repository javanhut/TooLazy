//! Running and launching apps, and finding them on disk.
use crate::{on_main, put, text, Passed};
use block2::RcBlock;
use objc2::rc::{autoreleasepool, Retained};
use objc2_app_kit::{NSApplicationActivationPolicy, NSRunningApplication, NSWorkspace, NSWorkspaceOpenConfiguration};
use objc2_foundation::{NSError, NSHomeDirectory, NSString, NSURL};
use std::ffi::c_char;
use std::path::Path;
use std::sync::mpsc;
use std::time::Duration;

const NAME_MAX: usize = 512;
const PATH_MAX: usize = 4096;

#[repr(C)]
pub struct App {
    pid: i32,
    name: [c_char; NAME_MAX],
    bundle: [c_char; NAME_MAX],
    path: [c_char; PATH_MAX],
}

fn name_of(app: &NSRunningApplication) -> String {
    app.localizedName().map_or(String::new(), |name| name.to_string())
}
fn path_of(app: &NSRunningApplication) -> String {
    app.bundleURL().and_then(|url| url.path()).map_or(String::new(), |path| path.to_string())
}
fn bundle_of(app: &NSRunningApplication) -> String {
    app.bundleIdentifier().map_or(String::new(), |bundle| bundle.to_string())
}

/// Describes an app, and returns whether there is one.
unsafe fn fill(app: Option<Retained<NSRunningApplication>>, out: *mut App) -> i32 {
    let Some(app) = app else { return 0 };
    if !out.is_null() {
        out.write_bytes(0, 1);
        (*out).pid = app.processIdentifier();
        put((*out).name.as_mut_ptr(), NAME_MAX, &name_of(&app));
        put((*out).bundle.as_mut_ptr(), NAME_MAX, &bundle_of(&app));
        put((*out).path.as_mut_ptr(), PATH_MAX, &path_of(&app));
    }
    1
}

/// Matches the way a person would name an app: what it is called, or its bundle identity,
/// or its file name without ".app".
fn matches(app: &NSRunningApplication, wanted: &str) -> bool {
    let wanted = wanted.to_lowercase();
    if wanted.is_empty() {
        return false; // or it would match anything unnamed
    }
    let path = path_of(app);
    let file = Path::new(&path).file_stem().map_or(String::new(), |stem| stem.to_string_lossy().into_owned());
    [name_of(app), bundle_of(app), file].iter().any(|candidate| candidate.to_lowercase() == wanted)
}

/// The app in front. 1 if there is one.
#[no_mangle]
pub unsafe extern "C" fn tl_app_front(out: *mut App) -> i32 {
    on_main(|_| fill(NSWorkspace::sharedWorkspace().frontmostApplication(), out))
}

/// The app with a process id. 1 if there is one.
#[no_mangle]
pub unsafe extern "C" fn tl_app_pid(pid: i32, out: *mut App) -> i32 {
    on_main(|_| fill(NSRunningApplication::runningApplicationWithProcessIdentifier(pid), out))
}

/// A running app matching the name, bundle identity or file name. 1 if found.
#[no_mangle]
pub unsafe extern "C" fn tl_app_named(name: *const c_char, out: *mut App) -> i32 {
    on_main(|_| fill(NSWorkspace::sharedWorkspace().runningApplications().iter().find(|app| matches(app, text(name))), out))
}

fn find_on_disk(wanted: &str) -> Option<String> {
    let workspace = NSWorkspace::sharedWorkspace();
    if let Some(url) = workspace.URLForApplicationWithBundleIdentifier(&NSString::from_str(wanted)) {
        return url.path().map(|path| path.to_string());
    }
    if wanted.contains('/') {
        return None;
    }
    let own = format!("{}/Applications", NSHomeDirectory());
    let folders = [
        "/Applications",
        "/System/Applications",
        "/System/Applications/Utilities",
        "/Applications/Utilities",
        &own,
        "/System/Library/CoreServices",
    ];
    folders.iter().map(|folder| format!("{folder}/{wanted}.app")).find(|path| Path::new(path).exists())
}

/// Finds an app on disk by name or bundle identity. 1 if found.
#[no_mangle]
pub unsafe extern "C" fn tl_app_find(name: *const c_char, out: *mut c_char, capacity: i32) -> i32 {
    if name.is_null() {
        return 0;
    }
    on_main(|_| match find_on_disk(text(name)) {
        Some(path) => {
            put(out, capacity as usize, &path);
            1
        }
        None => 0,
    })
}

/// Opens the bundle at path and waits for it to be running. 1 if it started, else error
/// says why. It doesn't take the main thread: an app can take a while to start, and the
/// overlay and the approval prompt have to keep working.
#[no_mangle]
pub unsafe extern "C" fn tl_app_launch(path: *const c_char, out: *mut App, error: *mut c_char, capacity: i32) -> i32 {
    let explain = |reason: &str| put(error, capacity as usize, reason);
    explain("it took too long to open");
    if path.is_null() {
        return 0;
    }
    autoreleasepool(|_| {
        let (opened, wait) = mpsc::channel();
        let done = RcBlock::new(move |app: *mut NSRunningApplication, problem: *mut NSError| {
            let _ = opened.send(Passed((Retained::retain(app), Retained::retain(problem))));
        });
        let url = NSURL::fileURLWithPath(&NSString::from_str(text(path)));
        let how = NSWorkspaceOpenConfiguration::configuration();
        NSWorkspace::sharedWorkspace().openApplicationAtURL_configuration_completionHandler(&url, &how, Some(&done));
        match wait.recv_timeout(Duration::from_secs(30)) {
            Ok(Passed((Some(app), _))) => fill(Some(app), out),
            Ok(Passed((None, Some(problem)))) => {
                explain(&problem.localizedDescription().to_string());
                0
            }
            _ => 0,
        }
    })
}

/// Pids of running apps matching any of names. Returns how many, which can be more than
/// fit in capacity.
#[no_mangle]
pub unsafe extern "C" fn tl_app_pids(names: *const *const c_char, count: i32, out: *mut i32, capacity: i32) -> i32 {
    if names.is_null() || count <= 0 || out.is_null() {
        return 0;
    }
    let names: Vec<&str> = std::slice::from_raw_parts(names, count as usize).iter().map(|name| text(*name)).collect();
    on_main(|_| {
        let mut found = 0;
        for app in NSWorkspace::sharedWorkspace().runningApplications().iter() {
            if names.iter().any(|name| matches(&app, name)) {
                if found < capacity {
                    *out.add(found as usize) = app.processIdentifier();
                }
                found += 1;
            }
        }
        found
    })
}

/// The apps in the Dock, with their pids.
fn open_apps() -> Vec<(i32, String)> {
    let apps = NSWorkspace::sharedWorkspace().runningApplications();
    let shown = apps.iter().filter(|app| app.activationPolicy() == NSApplicationActivationPolicy::Regular);
    shown.map(|app| (app.processIdentifier(), name_of(&app).replace('\n', " "))).filter(|(_, name)| !name.is_empty()).collect()
}

/// The apps a person has open, the ones in the Dock, one per line as its pid, a tab and
/// its name. Leaves out this process.
#[no_mangle]
pub unsafe extern "C" fn tl_apps_open(out: *mut c_char, capacity: i32) {
    let own = std::process::id() as i32;
    let lines: Vec<String> =
        on_main(|_| open_apps()).iter().filter(|(pid, _)| *pid != own).map(|(pid, name)| format!("{pid}\t{name}")).collect();
    put(out, capacity.max(0) as usize, &lines.join("\n"));
}

/// The names of the apps in the Dock, sorted, one per line. The caller frees it.
#[no_mangle]
pub extern "C" fn tl_running_apps() -> *mut c_char {
    let mut names: Vec<String> = on_main(|_| open_apps()).into_iter().map(|(_, name)| name).collect();
    names.sort_by_key(|name| name.to_lowercase());
    crate::given(&names.join("\n"))
}
