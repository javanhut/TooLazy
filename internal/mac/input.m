// Posting mouse and keyboard events.
#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>

#include <pthread.h>
#include <stdint.h>

#include "mac.h"
#include "tl_internal.h"

// What we are holding down, so it can be let go however the work ends. A button or
// key that stays down makes the Mac unusable for the person.
static pthread_mutex_t gHeldLock = PTHREAD_MUTEX_INITIALIZER;
static BOOL gButtonHeld[2] = {NO, NO};  // left, right
static CGPoint gHeldAt = {0, 0};
static int gKeyHeld = -1;

// Never mute the person's own mouse and keyboard.
static CGEventSourceRef event_source(void) {
    CGEventSourceRef source = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
    if (source != NULL) CGEventSourceSetLocalEventsSuppressionInterval(source, 0);
    return source;
}

static void post(CGEventRef event, uint64_t flags) {
    if (event == NULL) return;
    CGEventSetFlags(event, (CGEventFlags)flags);
    CGEventSetIntegerValueField(event, kCGEventSourceUserData, tl_input_marker);
    CGEventPost(kCGHIDEventTap, event);
    CFRelease(event);
}

// CGEventCreate* return +1, which post() releases.
static CGEventRef mouse_event(CGEventType type, double x, double y, CGMouseButton button, int clicks) {
    CGEventSourceRef source = event_source();
    if (source == NULL) return NULL;
    CGPoint point = CGPointMake(x, y);
    CGEventRef event = CGEventCreateMouseEvent(source, type, point, button);
    CFRelease(source);
    if (event != NULL && clicks > 0) CGEventSetIntegerValueField(event, kCGMouseEventClickState, clicks);
    return event;
}

void tl_mouse_move(double x, double y) {
    post(mouse_event(kCGEventMouseMoved, x, y, kCGMouseButtonLeft, 0), 0);
}

static void hold_button(double x, double y, int right, BOOL held) {
    pthread_mutex_lock(&gHeldLock);
    gButtonHeld[right ? 1 : 0] = held;
    gHeldAt = CGPointMake(x, y);
    pthread_mutex_unlock(&gHeldLock);
}

void tl_mouse_down(double x, double y, int right, int clicks) {
    hold_button(x, y, right, YES);
    post(mouse_event(right ? kCGEventRightMouseDown : kCGEventLeftMouseDown, x, y,
                    right ? kCGMouseButtonRight : kCGMouseButtonLeft, clicks),
         0);
}

void tl_mouse_up(double x, double y, int right, int clicks) {
    post(mouse_event(right ? kCGEventRightMouseUp : kCGEventLeftMouseUp, x, y,
                    right ? kCGMouseButtonRight : kCGMouseButtonLeft, clicks),
         0);
    hold_button(x, y, right, NO);
}

void tl_mouse_drag(double x, double y) {
    hold_button(x, y, 0, YES);
    post(mouse_event(kCGEventLeftMouseDragged, x, y, kCGMouseButtonLeft, 1), 0);
}

static int32_t clamp_int32(double value) {
    if (value > (double)INT32_MAX) return INT32_MAX;
    if (value < (double)INT32_MIN) return INT32_MIN;
    return (int32_t)value;
}

void tl_scroll(double dx, double dy) {
    CGEventSourceRef source = event_source();
    if (source == NULL) return;
    CGEventRef event = CGEventCreateScrollWheelEvent2(source, kCGScrollEventUnitPixel, 2,
                                                      clamp_int32(-dy), clamp_int32(-dx), 0);
    CFRelease(source);
    post(event, 0);
}

void tl_key(uint16_t code, uint64_t flags, int down) {
    pthread_mutex_lock(&gHeldLock);
    gKeyHeld = down ? code : -1;
    pthread_mutex_unlock(&gHeldLock);
    CGEventSourceRef source = event_source();
    if (source == NULL) return;
    CGEventRef event = CGEventCreateKeyboardEvent(source, (CGKeyCode)code, down ? true : false);
    CFRelease(source);
    post(event, flags);
}

void tl_release_held(void) {
    pthread_mutex_lock(&gHeldLock);
    BOOL left = gButtonHeld[0], right = gButtonHeld[1];
    CGPoint at = gHeldAt;
    int key = gKeyHeld;
    pthread_mutex_unlock(&gHeldLock);
    if (left) tl_mouse_up(at.x, at.y, 0, 1);
    if (right) tl_mouse_up(at.x, at.y, 1, 1);
    if (key >= 0) tl_key((uint16_t)key, 0, 0);
}

void tl_type_utf16(const uint16_t *units, int count) {
    if (units == NULL || count <= 0) return;
    CGEventSourceRef source = event_source();
    if (source == NULL) return;
    for (int down = 1; down >= 0; down--) {
        CGEventRef event = CGEventCreateKeyboardEvent(source, 0, down ? true : false);
        if (event == NULL) continue;
        CGEventKeyboardSetUnicodeString(event, (UniCharCount)count, (const UniChar *)units);
        post(event, 0);
    }
    CFRelease(source);
}

int tl_characters(const uint16_t *units, int count, int *lengths) {
    if (units == NULL || lengths == NULL || count <= 0) return 0;
    int found = 0;
    @autoreleasepool {
        NSString *text = [NSString stringWithCharacters:(const unichar *)units length:(NSUInteger)count];
        for (NSUInteger at = 0; at < text.length;) {
            NSRange range = [text rangeOfComposedCharacterSequenceAtIndex:at];
            lengths[found++] = (int)range.length;
            at = NSMaxRange(range);
        }
    }
    return found;
}
