// Application lifecycle, permissions, and the one place that marshals work onto
// the main thread.
#import <AppKit/AppKit.h>

#include <string.h>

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

void tl_prepare(void) {
    [NSApplication sharedApplication];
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
