//! Secrets in the person's login keychain. macOS ties each to the app that saved it, and
//! asks the person before any other gets to read it.
use crate::{given, text};
use objc2::rc::{autoreleasepool, Retained};
use objc2::runtime::AnyObject;
use objc2::Message;
use objc2_foundation::{ns_string, NSBundle, NSData, NSMutableDictionary, NSNumber, NSString};
use std::ffi::c_char;
use std::ptr::{null, null_mut};

#[link(name = "Security", kind = "framework")]
extern "C" {
    fn SecItemCopyMatching(query: *const Item, result: *mut *mut NSData) -> i32;
    fn SecItemAdd(item: *const Item, result: *mut *mut AnyObject) -> i32;
    fn SecItemUpdate(query: *const Item, changes: *const Item) -> i32;
    fn SecItemDelete(query: *const Item) -> i32;
    fn SecCopyErrorMessageString(status: i32, reserved: *const AnyObject) -> *mut NSString;
    static kSecClass: &'static NSString;
    static kSecClassGenericPassword: &'static NSString;
    static kSecAttrService: &'static NSString;
    static kSecAttrAccount: &'static NSString;
    static kSecAttrLabel: &'static NSString;
    static kSecReturnData: &'static NSString;
    static kSecValueData: &'static NSString;
}
const NOT_FOUND: i32 = -25300;

type Item = NSMutableDictionary<NSString, AnyObject>;

fn set<T: Message>(item: &Item, key: &NSString, value: &T) {
    // Dictionaries hold any object.
    let value = unsafe { &*(value as *const T as *const AnyObject) };
    item.insert(key, value);
}

/// The item with this name, of this app: TooLazy Dev has its own.
unsafe fn named(name: *const c_char) -> Retained<Item> {
    let item = Item::new();
    set(&item, kSecClass, kSecClassGenericPassword);
    let app = NSBundle::mainBundle().bundleIdentifier();
    set(&item, kSecAttrService, app.as_deref().unwrap_or(ns_string!("toolazy")));
    set(&item, kSecAttrAccount, &*NSString::from_str(text(name)));
    item
}

/// Whether a secret was saved. It doesn't ask for its data, so macOS never asks the
/// person.
#[no_mangle]
pub unsafe extern "C" fn tl_secret_exists(name: *const c_char) -> i32 {
    autoreleasepool(|_| (SecItemCopyMatching(&*named(name), null_mut()) == 0) as i32)
}

/// Reads a secret, which the caller frees. NULL if there's none. This and tl_secret_save
/// return 0, or what went wrong, for tl_secret_problem.
#[no_mangle]
pub unsafe extern "C" fn tl_secret_read(name: *const c_char, value: *mut *mut c_char) -> i32 {
    *value = null_mut();
    autoreleasepool(|_| {
        let query = named(name);
        set(&query, kSecReturnData, &*NSNumber::new_bool(true));
        let mut data = null_mut();
        let status = SecItemCopyMatching(&*query, &mut data);
        if status == NOT_FOUND {
            return 0;
        }
        if status == 0 {
            if let Some(data) = Retained::from_raw(data) {
                *value = given(&String::from_utf8_lossy(&data.to_vec()));
            }
        }
        status
    })
}

/// Replaces a secret. An empty value removes it.
#[no_mangle]
pub unsafe extern "C" fn tl_secret_save(name: *const c_char, value: *const c_char) -> i32 {
    autoreleasepool(|_| {
        let item = named(name);
        let value = text(value);
        if value.is_empty() {
            let status = SecItemDelete(&*item);
            return if status == NOT_FOUND { 0 } else { status };
        }
        // Update first, which keeps the previous one if that fails.
        let data = NSData::with_bytes(value.as_bytes());
        let changes = Item::new();
        set(&changes, kSecValueData, &*data);
        let status = SecItemUpdate(&*item, &*changes);
        if status != NOT_FOUND {
            return status;
        }
        set(&item, kSecAttrLabel, &*NSString::from_str(&format!("TooLazy: {}", text(name))));
        set(&item, kSecValueData, &*data);
        SecItemAdd(&*item, null_mut())
    })
}

/// Says what went wrong. The caller frees it.
#[no_mangle]
pub unsafe extern "C" fn tl_secret_problem(status: i32) -> *mut c_char {
    let message = Retained::from_raw(SecCopyErrorMessageString(status, null()));
    given(&message.map_or(format!("error {status}"), |message| message.to_string()))
}
