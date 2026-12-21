// Streaming a display. Always having the newest frame, and knowing when
// the screen last changed, replaces a slow "act, sleep, screenshot" cycle.
#import <AppKit/AppKit.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>

#include <pthread.h>
#include <string.h>

#include "mac.h"
#include "tl_internal.h"

// A blinking text cursor shouldn't look like the app is still busy.
static const double tl_dirty_threshold = 400.0;

@interface TLStream : NSObject <SCStreamOutput, SCStreamDelegate>
@end

static SCStream *gStream = nil;
static TLStream *gOutput = nil;
static dispatch_queue_t gQueue = NULL;
static pthread_mutex_t gLock = PTHREAD_MUTEX_INITIALIZER;
static CVPixelBufferRef gFrame = NULL;
static double gLastChange = 0;
// What the current stream shows.
static uint32_t gDisplay = 0;
static int gWidth = 0, gHeight = 0;

static void forget_stream(SCStream *stopped);

@implementation TLStream

- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sample ofType:(SCStreamOutputType)type {
    if (type != SCStreamOutputTypeScreen) return;
    NSArray *attachments = (NSArray *)CMSampleBufferGetSampleAttachmentsArray(sample, false);
    if (attachments.count == 0) return;
    NSDictionary *info = attachments.firstObject;
    NSNumber *status = info[SCStreamFrameInfoStatus];
    if (status == nil || status.integerValue != SCFrameStatusComplete) return;
    CVImageBufferRef image = CMSampleBufferGetImageBuffer(sample);
    if (image == NULL) return;

    NSArray *dirty = info[SCStreamFrameInfoDirtyRects];
    double area = 0;
    if (dirty == nil) {
        area = INFINITY;
    } else {
        for (id item in dirty) {
            CGRect rect;
            if (CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)item, &rect)) {
                area += rect.size.width * rect.size.height;
            }
        }
    }

    pthread_mutex_lock(&gLock);
    if (stream != gStream) {  // a last frame from a stream that was replaced
        pthread_mutex_unlock(&gLock);
        return;
    }
    CVPixelBufferRetain(image);
    if (gFrame != NULL) CVPixelBufferRelease(gFrame);
    gFrame = image;
    if (area > tl_dirty_threshold) gLastChange = tl_now();
    pthread_mutex_unlock(&gLock);
}

- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
    const char *reason = error.localizedDescription.UTF8String;
    fprintf(stderr, "Screen capture stopped: %s\n", reason == NULL ? "unknown reason" : reason);
    forget_stream(stream);
}

@end

// Forgets the stream after it stops, so the next use starts a new one.
static void forget_stream(SCStream *stopped) {
    pthread_mutex_lock(&gLock);
    if (stopped != gStream) {
        pthread_mutex_unlock(&gLock);
        return;
    }
    if (gFrame != NULL) {
        CVPixelBufferRelease(gFrame);
        gFrame = NULL;
    }
    // Autoreleased, not released: this can run inside the stream's own callback.
    [gStream autorelease];
    [gOutput autorelease];
    gStream = nil;
    gOutput = nil;
    pthread_mutex_unlock(&gLock);
}

// Waits for a completion handler. It runs on a background queue, so this is safe
// as long as the main thread never calls it.
static BOOL finished(dispatch_semaphore_t ready) {
    BOOL done = dispatch_semaphore_wait(ready, dispatch_time(DISPATCH_TIME_NOW, 10 * NSEC_PER_SEC)) == 0;
    dispatch_release(ready);  // the handler's block keeps its own reference
    return done;
}

static void explain(char *error, int capacity, NSError *failure) {
    const char *reason = failure.localizedDescription.UTF8String;
    tl_copy(error, (size_t)capacity, reason == NULL ? "unknown reason" : reason);
}

// Builds a filter, limited to pids unless count is -1. Returns +1 or nil.
static SCContentFilter *make_filter(uint32_t wanted, const int *pids, int count, char *error, int capacity) {
    __block SCShareableContent *content = nil;
    __block NSError *failure = nil;
    dispatch_semaphore_t ready = dispatch_semaphore_create(0);
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO
                                               onScreenWindowsOnly:NO
                                                 completionHandler:^(SCShareableContent *shareable, NSError *problem) {
                                                     content = [shareable retain];
                                                     failure = [problem retain];
                                                     dispatch_semaphore_signal(ready);
                                                 }];
    if (!finished(ready)) {
        tl_copy(error, (size_t)capacity, "macOS took too long to answer");
        return nil;
    }
    [content autorelease];
    [failure autorelease];
    if (content == nil) {
        explain(error, capacity, failure);
        return nil;
    }

    SCDisplay *display = nil;
    for (SCDisplay *candidate in content.displays) {
        if (candidate.displayID == wanted) display = candidate;
    }
    if (display == nil) {
        tl_copy(error, (size_t)capacity, "that display isn't available for capture");
        return nil;
    }

    NSMutableArray<SCRunningApplication *> *chosen = [NSMutableArray array];
    for (SCRunningApplication *app in content.applications) {
        if (count < 0 && app.processID == getpid()) [chosen addObject:app];
        for (int index = 0; index < count; index++) {
            if (app.processID == pids[index]) {
                [chosen addObject:app];
                break;
            }
        }
    }
    if (count < 0) {
        return [[SCContentFilter alloc] initWithDisplay:display excludingApplications:chosen exceptingWindows:@[]];
    }
    return [[SCContentFilter alloc] initWithDisplay:display includingApplications:chosen exceptingWindows:@[]];
}

static BOOL has_frame(void) {
    pthread_mutex_lock(&gLock);
    BOOL have = gFrame != NULL;
    pthread_mutex_unlock(&gLock);
    return have;
}

static int start_stream(uint32_t display, const int *pids, int count, int width, int height, char *error, int capacity) {
    SCContentFilter *filter = [make_filter(display, pids, count, error, capacity) autorelease];
    if (filter == nil) return 0;

    SCStreamConfiguration *configuration = [[[SCStreamConfiguration alloc] init] autorelease];
    configuration.width = (size_t)width;
    configuration.height = (size_t)height;
    configuration.minimumFrameInterval = CMTimeMake(1, 30);
    configuration.queueDepth = 5;
    // Otherwise moving the mouse counts as a screen change.
    configuration.showsCursor = NO;
    configuration.pixelFormat = kCVPixelFormatType_32BGRA;
    // The JPEG carries no color profile, so it has to be sRGB.
    configuration.colorSpaceName = kCGColorSpaceSRGB;

    TLStream *output = [[[TLStream alloc] init] autorelease];
    SCStream *stream = [[[SCStream alloc] initWithFilter:filter configuration:configuration delegate:output] autorelease];
    if (gQueue == NULL) gQueue = dispatch_queue_create("toolazy.screen", DISPATCH_QUEUE_SERIAL);
    NSError *refused = nil;
    if (![stream addStreamOutput:output type:SCStreamOutputTypeScreen sampleHandlerQueue:gQueue error:&refused]) {
        explain(error, capacity, refused);
        return 0;
    }

    // Before it starts, so its first frame is recognized as current.
    pthread_mutex_lock(&gLock);
    gStream = [stream retain];
    gOutput = [output retain];
    gDisplay = display;
    gWidth = width;
    gHeight = height;
    pthread_mutex_unlock(&gLock);

    __block NSError *failure = nil;
    dispatch_semaphore_t ready = dispatch_semaphore_create(0);
    [stream startCaptureWithCompletionHandler:^(NSError *problem) {
        failure = [problem retain];
        dispatch_semaphore_signal(ready);
    }];
    if (!finished(ready)) {
        forget_stream(stream);
        [stream stopCaptureWithCompletionHandler:nil];
        tl_copy(error, (size_t)capacity, "macOS took too long to start it");
        return 0;
    }
    if (failure != nil) {
        forget_stream(stream);
        explain(error, capacity, failure);
        [failure release];
        return 0;
    }

    // Wait for the first frame so the caller never sees an empty screen.
    for (int tries = 0; tries < 200 && !has_frame(); tries++) usleep(10000);
    return 1;
}

int tl_screen_start(uint32_t display, const int *pids, int count, int width, int height, char *error, int capacity) {
    @autoreleasepool {
        pthread_mutex_lock(&gLock);
        SCStream *current = [[gStream retain] autorelease];
        BOOL same = gDisplay == display && gWidth == width && gHeight == height;
        pthread_mutex_unlock(&gLock);
        if (current != nil && same) return 1;
        if (current != nil) {
            forget_stream(current);
            [current stopCaptureWithCompletionHandler:nil];
        }
        return start_stream(display, pids, count, width, height, error, capacity);
    }
}

int tl_screen_refresh(const int *pids, int count, char *error, int capacity) {
    @autoreleasepool {
        pthread_mutex_lock(&gLock);
        SCStream *stream = [[gStream retain] autorelease];
        uint32_t display = gDisplay;
        pthread_mutex_unlock(&gLock);
        if (stream == nil) return 1;  // the next start reads the apps anyway
        SCContentFilter *filter = [make_filter(display, pids, count, error, capacity) autorelease];
        if (filter == nil) return 0;

        __block NSError *failure = nil;
        dispatch_semaphore_t ready = dispatch_semaphore_create(0);
        [stream updateContentFilter:filter
                  completionHandler:^(NSError *problem) {
                      failure = [problem retain];
                      dispatch_semaphore_signal(ready);
                  }];
        if (!finished(ready)) {
            tl_copy(error, (size_t)capacity, "macOS took too long to update it");
            return 0;
        }
        if (failure == nil) return 1;
        explain(error, capacity, failure);
        [failure release];
        return 0;
    }
}

void tl_screen_stop(void) {
    @autoreleasepool {
        pthread_mutex_lock(&gLock);
        SCStream *stream = [[gStream retain] autorelease];
        pthread_mutex_unlock(&gLock);
        if (stream == nil) return;
        forget_stream(stream);
        [stream stopCaptureWithCompletionHandler:nil];
    }
}

int tl_screen_copy(unsigned char *dst, int width, int height) {
    if (dst == NULL) return 0;
    pthread_mutex_lock(&gLock);
    CVPixelBufferRef frame = gFrame == NULL ? NULL : CVPixelBufferRetain(gFrame);
    pthread_mutex_unlock(&gLock);
    if (frame == NULL) return 0;

    int ok = 0;
    if (CVPixelBufferGetWidth(frame) == (size_t)width && CVPixelBufferGetHeight(frame) == (size_t)height &&
        CVPixelBufferLockBaseAddress(frame, kCVPixelBufferLock_ReadOnly) == kCVReturnSuccess) {
        const unsigned char *base = CVPixelBufferGetBaseAddress(frame);
        size_t stride = CVPixelBufferGetBytesPerRow(frame);
        for (int row = 0; base != NULL && row < height; row++) {
            const unsigned char *from = base + (size_t)row * stride;
            for (int column = 0; column < width; column++, from += 4, dst += 4) {
                dst[0] = from[2];
                dst[1] = from[1];
                dst[2] = from[0];
                dst[3] = 255;
            }
        }
        ok = base != NULL;
        CVPixelBufferUnlockBaseAddress(frame, kCVPixelBufferLock_ReadOnly);
    }
    CVPixelBufferRelease(frame);
    return ok;
}

double tl_screen_last_change(void) {
    pthread_mutex_lock(&gLock);
    double changed = gLastChange;
    pthread_mutex_unlock(&gLock);
    return changed;
}
