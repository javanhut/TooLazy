// Recognize visible text locally in apps that draw their own controls.
#import <Vision/Vision.h>
#include "mac.h"
#include "tl_internal.h"

int tl_read_pixels(const unsigned char *data, int length, char *out, int capacity) {
    @autoreleasepool {
        NSData *image = [NSData dataWithBytes:data length:length];
        VNImageRequestHandler *handler = [[[VNImageRequestHandler alloc] initWithData:image options:@{}] autorelease];
        VNRecognizeTextRequest *request = [[[VNRecognizeTextRequest alloc] init] autorelease];
        request.recognitionLevel = VNRequestTextRecognitionLevelFast;
        request.usesLanguageCorrection = NO;
        NSError *error = nil;
        if (![handler performRequests:@[request] error:&error]) {
            tl_copy(out, capacity, error.localizedDescription.UTF8String);
            return 0;
        }
        NSMutableArray *lines = [NSMutableArray array];
        for (VNRecognizedTextObservation *item in request.results) {
            VNRecognizedText *text = [item topCandidates:1].firstObject;
            if (text.string.length == 0) continue;
            CGRect box = item.boundingBox;
            [lines addObject:@{@"text":text.string, @"x":@(CGRectGetMidX(box)), @"y":@(1-CGRectGetMidY(box))}];
        }
        NSData *json = [NSJSONSerialization dataWithJSONObject:lines options:0 error:NULL];
        if (!json || json.length >= capacity) {
            tl_copy(out, capacity, "Too much text in this window");
            return 0;
        }
        memcpy(out, json.bytes, json.length);
        out[json.length] = 0;
        return 1;
    }
}
