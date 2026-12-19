// Hearing the person and talking back. Recognition is only ever done on this
// Mac: if it can't be, voice doesn't start.
#import <AVFoundation/AVFoundation.h>
#import <Speech/Speech.h>

#include "mac.h"
#include "tl_internal.h"

static AVAudioEngine *gEngine = nil;
static SFSpeechRecognizer *gRecognizer = nil;
static AVSpeechSynthesizer *gVoice = nil;

// Guards everything below, which the audio thread and Go both use.
static NSLock *gVoiceLock = nil;
static SFSpeechAudioBufferRecognitionRequest *gRequest = nil;
static SFSpeechRecognitionTask *gTask = nil;
static NSString *gHeard = nil;
static double gHeardAt = 0;
static NSString *gProblem = nil;
static double gLevel = 0;
// Counts utterances, so a late result can't end up in the next one.
static NSUInteger gRound = 0;
static int gFailures = 0;

static void start_round(void);

static void heard(NSUInteger round, SFSpeechRecognitionResult *result, NSError *error) {
    BOOL again = NO;
    [gVoiceLock lock];
    if (round == gRound) {
        NSString *text = result.bestTranscription.formattedString;
        if (text.length > 0 && ![text isEqualToString:gHeard]) {
            [gHeard release];
            gHeard = [text copy];
            gHeardAt = tl_now();
            gFailures = 0;
        }
        // Recognition ends by itself after a silence. Carry on, unless there is
        // something to collect first, or it keeps failing.
        if ((error != nil || result.final) && gHeard.length == 0) {
            gFailures = error != nil ? gFailures + 1 : 0;
            if (gFailures < 20) {
                again = YES;
            } else if (gProblem == nil) {
                gProblem = [(error.localizedDescription ?: @"speech recognition stopped working") copy];
            }
        }
    }
    [gVoiceLock unlock];
    if (!again) return;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 300 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
        [gVoiceLock lock];
        BOOL current = round == gRound;
        [gVoiceLock unlock];
        if (current) start_round();
    });
}

static void start_round(void) {
    SFSpeechAudioBufferRecognitionRequest *request = [[SFSpeechAudioBufferRecognitionRequest alloc] init];
    request.shouldReportPartialResults = YES;
    request.requiresOnDeviceRecognition = YES;
    request.taskHint = SFSpeechRecognitionTaskHintDictation;
    request.addsPunctuation = YES;  // a full stop tells us they're done

    [gVoiceLock lock];
    NSUInteger round = ++gRound;
    SFSpeechRecognitionTask *old = gTask;
    [gRequest release];
    gRequest = request;
    gTask = nil;
    [gHeard release];
    gHeard = nil;
    gHeardAt = 0;
    [gVoiceLock unlock];
    [old cancel];
    [old release];

    SFSpeechRecognitionTask *task = [gRecognizer recognitionTaskWithRequest:request
                                                              resultHandler:^(SFSpeechRecognitionResult *result, NSError *error) {
                                                                  heard(round, result, error);
                                                              }];
    [gVoiceLock lock];
    if (round == gRound) {
        gTask = [task retain];
        task = nil;
    }
    [gVoiceLock unlock];
    [task cancel];  // replaced while it was starting
}

// Echo cancellation can deliver many channels; recognition wants one.
static AVAudioPCMBuffer *first_channel(AVAudioPCMBuffer *buffer) {
    if (buffer.format.channelCount == 1 || buffer.floatChannelData == NULL) return buffer;
    AVAudioFormat *mono = [[[AVAudioFormat alloc] initStandardFormatWithSampleRate:buffer.format.sampleRate
                                                                          channels:1] autorelease];
    AVAudioPCMBuffer *copy = [[[AVAudioPCMBuffer alloc] initWithPCMFormat:mono
                                                            frameCapacity:buffer.frameLength] autorelease];
    if (copy == nil) return buffer;
    copy.frameLength = buffer.frameLength;
    NSUInteger stride = buffer.stride;
    for (AVAudioFrameCount frame = 0; frame < buffer.frameLength; frame++) {
        copy.floatChannelData[0][frame] = buffer.floatChannelData[0][frame * stride];
    }
    return copy;
}

double tl_loudness(const float *samples, NSUInteger count, NSUInteger stride) {
    if (samples == NULL || count == 0) return 0;
    double sum = 0;
    for (NSUInteger index = 0; index < count; index++) sum += samples[index * stride] * samples[index * stride];
    double decibels = 10 * log10(sum / (double)count + 1e-10);
    return MAX(0, MIN(1, (decibels + 55) / 45));  // from a quiet room to speaking up
}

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

void tl_request_speech(void) {
    [SFSpeechRecognizer requestAuthorization:^(SFSpeechRecognizerAuthorizationStatus status) {}];
}

int tl_speech_permission(void) {
    SFSpeechRecognizerAuthorizationStatus status = [SFSpeechRecognizer authorizationStatus];
    return status == SFSpeechRecognizerAuthorizationStatusNotDetermined  ? 0
           : status == SFSpeechRecognizerAuthorizationStatusAuthorized ? 2
                                                                        : 1;
}

static BOOL permitted(char *error, int capacity) {
    __block BOOL speech = NO;
    BOOL microphone = NO;
    dispatch_semaphore_t ready = dispatch_semaphore_create(0);
    [SFSpeechRecognizer requestAuthorization:^(SFSpeechRecognizerAuthorizationStatus status) {
        speech = status == SFSpeechRecognizerAuthorizationStatusAuthorized;
        dispatch_semaphore_signal(ready);
    }];
    dispatch_semaphore_wait(ready, DISPATCH_TIME_FOREVER);
    dispatch_release(ready);
    if (speech) microphone = tl_ask_for_microphone();
    if (speech && microphone) return YES;
    tl_copy(error, (size_t)capacity,
            speech ? "macOS hasn't granted Microphone access to the app that started toolazy"
                   : "macOS hasn't granted Speech Recognition to the app that started toolazy");
    return NO;
}

int tl_voice_start(char *error, int capacity) {
    if (gEngine != nil) return 1;
    @autoreleasepool {
        if (!permitted(error, capacity)) return 0;
        if (gVoiceLock == nil) gVoiceLock = [[NSLock alloc] init];
        [gRecognizer release];
        gRecognizer = [[SFSpeechRecognizer alloc] init];  // the person's own language
        if (gRecognizer == nil || !gRecognizer.supportsOnDeviceRecognition) {
            tl_copy(error, (size_t)capacity, "this Mac can't recognize your language without sending audio to a server");
            return 0;
        }
        gEngine = [[AVAudioEngine alloc] init];
        BOOL cancels_echo = [gEngine.inputNode setVoiceProcessingEnabled:YES error:NULL];
        AVAudioFormat *format = [gEngine.inputNode outputFormatForBus:0];
        if (format.sampleRate <= 0 || format.channelCount == 0) {
            tl_copy(error, (size_t)capacity, "there is no microphone");
            [gEngine release];
            gEngine = nil;
            return 0;
        }
// Its replacement only exists from macOS 27 on, and we support 14.
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
        [gEngine.inputNode installTapOnBus:0
                                bufferSize:1024
                                    format:format
                                     block:^(AVAudioPCMBuffer *buffer, AVAudioTime *when) {
                                         AVAudioPCMBuffer *mono = first_channel(buffer);
                                         double level = mono.floatChannelData == NULL
                                                            ? 0
                                                            : tl_loudness(mono.floatChannelData[0], mono.frameLength, mono.stride);
                                         [gVoiceLock lock];
                                         gLevel = level;
                                         [gRequest appendAudioPCMBuffer:mono];
                                         [gVoiceLock unlock];
                                     }];
#pragma clang diagnostic pop
        start_round();
        NSError *failure = nil;
        [gEngine prepare];
        if (![gEngine startAndReturnError:&failure]) {
            tl_copy(error, (size_t)capacity, failure.localizedDescription.UTF8String);
            [gEngine.inputNode removeTapOnBus:0];
            [gEngine release];
            gEngine = nil;
            return 0;
        }
        return cancels_echo ? 1 : 2;
    }
}

double tl_voice_heard(char *out, int capacity) {
    tl_copy(out, (size_t)capacity, "");
    if (gVoiceLock == nil) return 0;
    [gVoiceLock lock];
    @autoreleasepool {
        tl_copy(out, (size_t)capacity, gHeard.UTF8String);
    }
    double at = gHeardAt;
    [gVoiceLock unlock];
    return at;
}

void tl_voice_next(void) {
    if (gEngine == nil) return;
    @autoreleasepool {
        start_round();
    }
}

void tl_voice_problem(char *out, int capacity) {
    tl_copy(out, (size_t)capacity, "");
    if (gVoiceLock == nil) return;
    [gVoiceLock lock];
    @autoreleasepool {
        // Plugging in headphones stops the engine; starting it again is enough.
        if (gProblem == nil && gEngine != nil && !gEngine.running && ![gEngine startAndReturnError:NULL]) {
            gProblem = [@"the microphone stopped working" copy];
        }
        tl_copy(out, (size_t)capacity, gProblem.UTF8String);
    }
    [gVoiceLock unlock];
}

void tl_voice_stop(void) {
    if (gEngine == nil) return;
    @autoreleasepool {
        [gEngine.inputNode removeTapOnBus:0];
        [gEngine stop];
        // Otherwise the engine would keep the microphone, and its light, on.
        [gEngine.inputNode setVoiceProcessingEnabled:NO error:NULL];
        [gVoiceLock lock];
        gRound++;  // whatever still arrives is too late
        SFSpeechRecognitionTask *task = gTask;
        gTask = nil;
        [gRequest release];
        gRequest = nil;
        [gHeard release];
        gHeard = nil;
        [gProblem release];
        gProblem = nil;
        gHeardAt = gLevel = 0;
        gFailures = 0;
        [gEngine release];
        gEngine = nil;
        [gVoiceLock unlock];
        [task cancel];
        [task release];
    }
}

double tl_voice_level(void) {
    if (gVoiceLock == nil) return 0;
    [gVoiceLock lock];
    double level = gLevel;
    [gVoiceLock unlock];
    return level;
}

#pragma mark - Speaking

// Used on the main thread only, where the synthesizer calls its delegate too.
static int gQueued = 0, gSpeaking = 0, gUnits = 0;
static NSMapTable<AVSpeechUtterance *, NSNumber *> *gNumbers = nil;

@interface TLSpeech : NSObject <AVSpeechSynthesizerDelegate>
@end

@implementation TLSpeech

- (void)speechSynthesizer:(AVSpeechSynthesizer *)voice didStartSpeechUtterance:(AVSpeechUtterance *)utterance {
    gSpeaking = [[gNumbers objectForKey:utterance] intValue];
    gUnits = 0;
}

- (void)speechSynthesizer:(AVSpeechSynthesizer *)voice
    willSpeakRangeOfSpeechString:(NSRange)range
                       utterance:(AVSpeechUtterance *)utterance {
    gUnits = (int)NSMaxRange(range);
}

- (void)speechSynthesizer:(AVSpeechSynthesizer *)voice didFinishSpeechUtterance:(AVSpeechUtterance *)utterance {
    gUnits = (int)utterance.speechString.length;
}

@end

static void prepare_voice(void) {
    if (gVoice != nil) return;
    gVoice = [[AVSpeechSynthesizer alloc] init];
    gVoice.delegate = [[TLSpeech alloc] init];  // weak there, and needed as long as we run
    gNumbers = [[NSMapTable weakToStrongObjectsMapTable] retain];
}

void tl_say_prepare(void) {
    tl_on_main(^{
        prepare_voice();
        AVSpeechUtterance *words = [AVSpeechUtterance speechUtteranceWithString:@"Ready."];
        // Rendered, but never played.
        static AVSpeechSynthesizer *rehearsal = nil;
        if (rehearsal == nil) rehearsal = [[AVSpeechSynthesizer alloc] init];
        [rehearsal writeUtterance:words toBufferCallback:^(AVAudioBuffer *buffer) {}];
    });
}

int tl_say(const char *text, double volume) {
    __block int number = 0;
    tl_on_main(^{
        NSString *words = text == NULL ? nil : [NSString stringWithUTF8String:text];
        number = ++gQueued;
        if (words.length == 0) return;
        prepare_voice();
        AVSpeechUtterance *utterance = [AVSpeechUtterance speechUtteranceWithString:words];
        utterance.volume = (float)volume;
        [gNumbers setObject:@(number) forKey:utterance];
        [gVoice speakUtterance:utterance];
    });
    return number;
}

void tl_say_stop(void) {
    tl_on_main(^{
        [gVoice stopSpeakingAtBoundary:AVSpeechBoundaryImmediate];
    });
}

int tl_saying(void) {
    __block int speaking = 0;
    tl_on_main(^{
        speaking = gVoice.speaking ? 1 : 0;
    });
    return speaking;
}

void tl_say_position(int *number, int *units) {
    tl_on_main(^{
        *number = gSpeaking;
        *units = gUnits;
    });
}
