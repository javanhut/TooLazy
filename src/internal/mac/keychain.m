// Secrets in the person's login keychain. macOS ties each to the app that saved it, and
// asks the person before any other gets to read it.
#import <Foundation/Foundation.h>
#import <Security/Security.h>

#include <string.h>

#include "mac.h"

// The item with this name, of this app: TooLazy Dev has its own.
static NSMutableDictionary *item_named(const char *name) {
    return [NSMutableDictionary dictionaryWithDictionary:@{
        (id)kSecClass : (id)kSecClassGenericPassword,
        (id)kSecAttrService : NSBundle.mainBundle.bundleIdentifier ?: @"toolazy",
        (id)kSecAttrAccount : [NSString stringWithUTF8String:name],
    }];
}

int tl_secret_exists(const char *name) {
    @autoreleasepool {
        // Without asking for its data, so this never has macOS ask the person.
        return SecItemCopyMatching((CFDictionaryRef)item_named(name), NULL) == errSecSuccess;
    }
}

int tl_secret_read(const char *name, char **value) {
    @autoreleasepool {
        *value = NULL;
        NSMutableDictionary *query = item_named(name);
        query[(id)kSecReturnData] = @YES;
        CFTypeRef data = NULL;
        OSStatus status = SecItemCopyMatching((CFDictionaryRef)query, &data);
        if (status == errSecItemNotFound) return errSecSuccess;
        if (status != errSecSuccess) return status;
        *value = strndup(((NSData *)data).bytes, ((NSData *)data).length);
        CFRelease(data);
        return errSecSuccess;
    }
}

int tl_secret_save(const char *name, const char *value) {
    @autoreleasepool {
        NSMutableDictionary *item = item_named(name);
        if (!*value) {
            OSStatus status = SecItemDelete((CFDictionaryRef)item);
            return status == errSecItemNotFound ? errSecSuccess : status;
        }
        // Preserve the previous credential if a replacement fails.
        NSData *data = [NSData dataWithBytes:value length:strlen(value)];
        NSDictionary *changes = @{ (id)kSecValueData : data };
        OSStatus status = SecItemUpdate((CFDictionaryRef)item, (CFDictionaryRef)changes);
        if (status != errSecItemNotFound) return status;
        item[(id)kSecAttrLabel] = [NSString stringWithFormat:@"TooLazy: %s", name];
        item[(id)kSecValueData] = data;
        return SecItemAdd((CFDictionaryRef)item, NULL);
    }
}

char *tl_secret_problem(int status) {
    @autoreleasepool {
        NSString *text = [(NSString *)SecCopyErrorMessageString(status, NULL) autorelease];
        return strdup((text ?: [NSString stringWithFormat:@"error %d", status]).UTF8String);
    }
}
