// Running and launching apps, and finding them on disk.
#import <AppKit/AppKit.h>

#include <string.h>

#include "mac.h"
#include "tl_internal.h"

static void fill_app(NSRunningApplication *app, tl_app *out) {
    if (app == nil || out == NULL) return;
    memset(out, 0, sizeof(*out));
    out->pid = (int)app.processIdentifier;
    tl_copy(out->name, TL_NAME_MAX, app.localizedName.UTF8String);
    tl_copy(out->bundle, TL_NAME_MAX, app.bundleIdentifier.UTF8String);
    tl_copy(out->path, TL_PATH_MAX, app.bundleURL.path.UTF8String);
}

// Matches the way a person would name an app: what it is called, or its bundle
// identity, or its file name without ".app".
static BOOL app_matches(NSRunningApplication *app, const char *name) {
    if (name == NULL) return NO;
    NSString *wanted = [NSString stringWithUTF8String:name];
    if (wanted.length == 0) return NO;  // or it would match anything unnamed
    NSArray<NSString *> *candidates = @[
        app.localizedName ?: @"", app.bundleIdentifier ?: @"",
        app.bundleURL.lastPathComponent.stringByDeletingPathExtension ?: @""
    ];
    for (NSString *candidate in candidates) {
        if ([candidate caseInsensitiveCompare:wanted] == NSOrderedSame) return YES;
    }
    return NO;
}

int tl_app_front(tl_app *out) {
    __block int found = 0;
    tl_on_main(^{
        NSRunningApplication *app = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (app == nil) return;
        fill_app(app, out);
        found = 1;
    });
    return found;
}

int tl_app_pid(int pid, tl_app *out) {
    __block int found = 0;
    tl_on_main(^{
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)pid];
        if (app == nil) return;
        fill_app(app, out);
        found = 1;
    });
    return found;
}

int tl_app_named(const char *name, tl_app *out) {
    __block int found = 0;
    tl_on_main(^{
        for (NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
            if (app_matches(app, name)) {
                fill_app(app, out);
                found = 1;
                return;
            }
        }
    });
    return found;
}

static NSString *find_on_disk(const char *name) {
    if (name == NULL) return nil;
    NSString *wanted = [NSString stringWithUTF8String:name];
    if (wanted == nil) return nil;
    NSURL *url = [NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:wanted];
    if (url != nil) return url.path;
    if ([wanted containsString:@"/"]) return nil;
    NSArray<NSString *> *folders = @[
        @"/Applications", @"/System/Applications", @"/System/Applications/Utilities", @"/Applications/Utilities",
        [NSHomeDirectory() stringByAppendingPathComponent:@"Applications"], @"/System/Library/CoreServices"
    ];
    NSString *file = [wanted stringByAppendingString:@".app"];
    for (NSString *folder in folders) {
        NSString *candidate = [folder stringByAppendingPathComponent:file];
        if ([NSFileManager.defaultManager fileExistsAtPath:candidate]) return candidate;
    }
    return nil;
}

int tl_app_find(const char *name, char *out, int capacity) {
    __block int found = 0;
    tl_on_main(^{
        NSString *path = find_on_disk(name);
        if (path == nil) return;
        tl_copy(out, (size_t)capacity, path.UTF8String);
        found = 1;
    });
    return found;
}

int tl_app_launch(const char *path, tl_app *out, char *error, int capacity) {
    tl_copy(error, (size_t)capacity, "it took too long to open");
    if (path == NULL) return 0;
    int started = 0;
    // Not on the main thread: an app can take a while to start, and the overlay
    // and the approval prompt have to keep working.
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path] ?: @""];
        __block NSRunningApplication *launched = nil;
        __block NSError *failure = nil;
        dispatch_semaphore_t ready = dispatch_semaphore_create(0);
        [NSWorkspace.sharedWorkspace openApplicationAtURL:url
                                            configuration:[NSWorkspaceOpenConfiguration configuration]
                                        completionHandler:^(NSRunningApplication *app, NSError *problem) {
                                            launched = [app retain];
                                            failure = [problem retain];
                                            dispatch_semaphore_signal(ready);
                                        }];
        if (dispatch_semaphore_wait(ready, dispatch_time(DISPATCH_TIME_NOW, 30 * NSEC_PER_SEC)) == 0) {
            if (launched != nil) {
                fill_app(launched, out);
                started = 1;
            } else if (failure != nil) {
                tl_copy(error, (size_t)capacity, failure.localizedDescription.UTF8String);
            }
            [launched release];
            [failure release];
        }
        dispatch_release(ready);
    }
    return started;
}

int tl_app_pids(const char *const *names, int count, int *out, int capacity) {
    if (names == NULL || count <= 0 || out == NULL) return 0;
    __block int written = 0;
    tl_on_main(^{
        for (NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
            for (int index = 0; index < count; index++) {
                if (app_matches(app, names[index])) {
                    if (written < capacity) out[written] = (int)app.processIdentifier;
                    written += 1;
                    break;
                }
            }
        }
    });
    return written;
}
