#import <AVFoundation/AVFoundation.h>

#include "mac.h"
#include "tl_internal.h"

BOOL tl_ask_for_microphone(void) {
    __block BOOL allowed = NO;
    dispatch_semaphore_t ready = dispatch_semaphore_create(0);
    [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio
                             completionHandler:^(BOOL granted) {
                                 allowed = granted;
                                 dispatch_semaphore_signal(ready);
                             }];
    dispatch_semaphore_wait(ready, DISPATCH_TIME_FOREVER);
    dispatch_release(ready);
    return allowed;
}

int tl_microphone_permission(void) {
    AVAuthorizationStatus status = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
    return status == AVAuthorizationStatusNotDetermined ? 0 : status == AVAuthorizationStatusAuthorized ? 2 : 1;
}

void tl_request_microphone(void) {
    [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL granted) {}];
}
