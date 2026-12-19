// Watching the person's real mouse and keyboard. They always win: any real
// input ends the current batch, and pressing Escape twice stops the AI until
// they allow it to resume.
#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>

#include <stdlib.h>

#include "mac.h"
#include "tl_internal.h"

static CFMachPortRef gTap = NULL;
static CFRunLoopSourceRef gSource = NULL;
static NSLock *gLock = nil;
static double gLastInput = 0;
static double gLastEscape = 0;
static BOOL gStopped = NO;

static CGEventRef tap_callback(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *context) {
    if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
        if (gTap != NULL) CGEventTapEnable(gTap, true);
        return event;
    }
    if (CGEventGetIntegerValueField(event, kCGEventSourceUserData) == tl_input_marker) return event;
    if (type == kCGEventMouseMoved) {
        // Ignore the jitter of a bumped desk.
        int64_t dx = CGEventGetIntegerValueField(event, kCGMouseEventDeltaX);
        int64_t dy = CGEventGetIntegerValueField(event, kCGMouseEventDeltaY);
        if (llabs(dx) + llabs(dy) <= 3) return event;
    }
    [gLock lock];
    double now = tl_now();
    gLastInput = now;
    if (type == kCGEventKeyDown && CGEventGetIntegerValueField(event, kCGKeyboardEventKeycode) == 53) {
        if (now - gLastEscape < 0.5) gStopped = YES;
        gLastEscape = now;
    }
    [gLock unlock];
    return event;
}

int tl_user_start(void) {
    if (gTap != NULL) return 1;
    if (gLock == nil) gLock = [[NSLock alloc] init];

    CGEventMask mask = 0;
    const CGEventType types[] = {kCGEventMouseMoved,        kCGEventLeftMouseDown,     kCGEventRightMouseDown,
                                 kCGEventOtherMouseDown,    kCGEventLeftMouseDragged,  kCGEventRightMouseDragged,
                                 kCGEventOtherMouseDragged, kCGEventScrollWheel,       kCGEventKeyDown};
    for (size_t index = 0; index < sizeof(types) / sizeof(types[0]); index++) {
        mask |= CGEventMaskBit(types[index]);
    }

    gTap = CGEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptionListenOnly, mask,
                            tap_callback, NULL);
    if (gTap == NULL) return 0;  // no way to interrupt, so the engine must not act

    gSource = CFMachPortCreateRunLoopSource(NULL, gTap, 0);
    if (gSource == NULL) {
        CFRelease(gTap);
        gTap = NULL;
        return 0;
    }
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
        CFRunLoopRef loop = CFRunLoopGetCurrent();
        CFRunLoopAddSource(loop, gSource, kCFRunLoopCommonModes);
        CFRunLoopRun();
    });
    return 1;
}

int tl_user_watching(void) {
    if (gTap == NULL) return 0;
    if (CGEventTapIsEnabled(gTap)) return 1;
    CGEventTapEnable(gTap, true);
    return CGEventTapIsEnabled(gTap) ? 1 : 0;
}

void tl_user_stop(void) {
    if (gLock == nil) return;
    [gLock lock];
    gStopped = YES;
    [gLock unlock];
}

double tl_user_idle_seconds(void) {
    if (gLock == nil) return 1e9;
    [gLock lock];
    double idle = tl_now() - gLastInput;
    [gLock unlock];
    return idle;
}

int tl_user_check(double since) {
    if (gLock == nil) return 0;
    [gLock lock];
    int verdict = 0;
    if (gStopped) {
        verdict = 1;
    } else if (gLastInput > since) {
        verdict = 2;
    }
    [gLock unlock];
    return verdict;
}

void tl_user_resume(void) {
    if (gLock == nil) return;
    [gLock lock];
    gStopped = NO;
    gLastInput = 0;
    [gLock unlock];
}
