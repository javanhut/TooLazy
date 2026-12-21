// Application lifecycle, permissions, and the one place that marshals work onto
// the main thread.
#import <AppKit/AppKit.h>

#include <string.h>

#include <libproc.h>

#include "mac.h"
#include "tl_internal.h"

void tl_on_main(dispatch_block_t work) {
    if ([NSThread isMainThread]) {
        @autoreleasepool {
            work();
        }
        return;
    }
    // NSCondition rather than a dispatch semaphore, so nothing has to be
    // released by hand under manual retain/release.
    NSCondition *condition = [[NSCondition alloc] init];
    __block BOOL done = NO;
    dispatch_block_t copied = [work copy];
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            copied();
        }
        [condition lock];
        done = YES;
        [condition broadcast];
        [condition unlock];
        [copied release];
    });
    [condition lock];
    while (!done) [condition wait];
    [condition unlock];
    [condition release];
}

double tl_now(void) {
    return CFAbsoluteTimeGetCurrent() + kCFAbsoluteTimeIntervalSince1970;
}

void tl_copy(char *destination, size_t capacity, const char *source) {
    if (destination == NULL || capacity == 0) return;
    if (source == NULL) {
        destination[0] = '\0';
        return;
    }
    strlcpy(destination, source, capacity);
}

@interface TLAppDelegate : NSObject <NSApplicationDelegate>
@end

@implementation TLAppDelegate

// Opening the app while it runs only sends it this. Without a Dock icon, it's how
// the person gets back a hidden sloth, or a question that's behind other windows.
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
    tl_widget_show(1);
    if (app.modalWindow != nil) {
        [app activateIgnoringOtherApps:YES];
        [app.modalWindow makeKeyAndOrderFront:nil];
    }
    return NO;
}

// Quitting from outside, as when logging out, doesn't go through Go.
- (void)applicationWillTerminate:(NSNotification *)notification {
    tl_release_held();
}

@end

void tl_prepare(void) {
    [NSApplication sharedApplication];
    NSApp.delegate = [[TLAppDelegate alloc] init];  // not retained by NSApp, so never released
    // An accessory app has no Dock icon and doesn't steal focus.
    [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

void tl_run(void) {
    @autoreleasepool {
        [NSApp run];
    }
}

int tl_trusted_ax(void) { return AXIsProcessTrusted() ? 1 : 0; }

int tl_trusted_screen(void) { return CGPreflightScreenCaptureAccess() ? 1 : 0; }

void tl_request_ax(void) {
    NSDictionary *options = @{(__bridge NSString *)kAXTrustedCheckOptionPrompt : @YES};
    AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)options);
}

void tl_request_screen(void) { CGRequestScreenCaptureAccess(); }

int tl_launcher(char *out, int capacity) {
    @autoreleasepool {
        pid_t pid = getppid();
        for (int depth = 0; pid > 1 && depth < 32; depth++) {
            NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
            if (app.bundleURL != nil && app.localizedName != nil) {
                tl_copy(out, (size_t)capacity, app.localizedName.UTF8String);
                return 1;
            }
            struct proc_bsdinfo info;
            if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, sizeof info) != (int)sizeof info) return 0;
            pid = (pid_t)info.pbi_ppid;
        }
        return 0;
    }
}

void tl_alert(const char *text) {
    tl_on_main(^{
        NSAlert *alert = [[[NSAlert alloc] init] autorelease];
        alert.messageText = @"TooLazy";
        alert.informativeText = [NSString stringWithUTF8String:text] ?: @"";
        [NSApp activateIgnoringOtherApps:YES];
        [alert runModal];
    });
}

void tl_open_privacy(const char *page) {
    @autoreleasepool {
        NSString *address = [NSString
            stringWithFormat:@"x-apple.systempreferences:com.apple.preference.security?Privacy_%s", page];
        [NSWorkspace.sharedWorkspace openURL:[NSURL URLWithString:address]];
    }
}

int tl_displays(tl_display *out, int capacity) {
    CGDirectDisplayID ids[16];
    uint32_t count = 0;
    if (out == NULL || CGGetActiveDisplayList(16, ids, &count) != kCGErrorSuccess) return 0;
    int written = 0;
    // The main one first, so it is always display 1.
    for (int wanted = 1; wanted >= 0; wanted--) {
        for (uint32_t index = 0; index < count && written < capacity; index++) {
            int main = ids[index] == CGMainDisplayID() ? 1 : 0;
            if (main != wanted) continue;
            CGRect bounds = CGDisplayBounds(ids[index]);
            tl_display *display = &out[written++];
            display->id = ids[index];
            display->x = bounds.origin.x;
            display->y = bounds.origin.y;
            display->w = bounds.size.width;
            display->h = bounds.size.height;
            display->main = main;
            display->scale = 1;
            CGDisplayModeRef mode = CGDisplayCopyDisplayMode(ids[index]);
            if (mode != NULL) {
                size_t points = CGDisplayModeGetWidth(mode);
                if (points > 0) display->scale = (double)CGDisplayModeGetPixelWidth(mode) / (double)points;
                CGDisplayModeRelease(mode);
            }
        }
    }
    return written;
}
