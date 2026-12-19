// Recording and playing raw audio at the same time, for models that take and give
// sound. One engine does both, so macOS can take what we play out of what we record.
#import <AVFoundation/AVFoundation.h>

#include "mac.h"
#include "tl_internal.h"

// The replacements for parts of this only exist from macOS 27 on, and we support 14.
#pragma clang diagnostic ignored "-Wdeprecated-declarations"

// Replaced only while holding gAudioLock, which the audio threads use as well.
static NSLock *gAudioLock = nil;
static AVAudioEngine *gAudio = nil;
static AVAudioPlayerNode *gPlayer = nil;
static BOOL gRecords = NO;
static NSMutableData *gRecorded = nil;
static int64_t gPlayed = 0, gQueuedSamples = 0;
// Counts flushes: stopping the player reports everything queued as played.
static NSUInteger gFlush = 0;

// Half a minute. If nobody collects it, the oldest goes first.
static const NSUInteger kRecordedMax = TL_AUDIO_RATE * 30 * sizeof(int16_t);
// Playback is counted in pieces this long, so this is how exact it is.
static const int kPiece = TL_AUDIO_RATE / 25;

static AVAudioFormat *play_format(void) {
    return [[[AVAudioFormat alloc] initStandardFormatWithSampleRate:TL_AUDIO_RATE channels:1] autorelease];
}

static void record(AVAudioPCMBuffer *buffer, AVAudioConverter *converter) {
    AVAudioFrameCount room =
        (AVAudioFrameCount)(buffer.frameLength * converter.outputFormat.sampleRate / buffer.format.sampleRate) + 32;
    AVAudioPCMBuffer *out = [[[AVAudioPCMBuffer alloc] initWithPCMFormat:converter.outputFormat
                                                           frameCapacity:room] autorelease];
    __block BOOL given = NO;
    [converter convertToBuffer:out
                         error:NULL
            withInputFromBlock:^AVAudioBuffer *(AVAudioPacketCount wanted, AVAudioConverterInputStatus *status) {
                *status = given ? AVAudioConverterInputStatus_NoDataNow : AVAudioConverterInputStatus_HaveData;
                if (given) return nil;
                given = YES;
                return buffer;
            }];
    if (out.frameLength == 0) return;
    [gAudioLock lock];
    [gRecorded appendBytes:out.int16ChannelData[0] length:out.frameLength * sizeof(int16_t)];
    if (gRecorded.length > kRecordedMax) {
        [gRecorded replaceBytesInRange:NSMakeRange(0, gRecorded.length - kRecordedMax) withBytes:NULL length:0];
    }
    [gAudioLock unlock];
}

void tl_audio_stop(void) {
    [gAudioLock lock];
    AVAudioEngine *engine = gAudio;
    AVAudioPlayerNode *player = gPlayer;
    BOOL records = gRecords;
    gAudio = nil;
    gPlayer = nil;
    gRecords = NO;
    gFlush++;
    gPlayed = gQueuedSamples = 0;
    [gRecorded setLength:0];
    [gAudioLock unlock];
    if (engine == nil) return;
    @autoreleasepool {
        if (records) [engine.inputNode removeTapOnBus:0];
        [player stop];
        [engine stop];
        if (records && player) [engine.inputNode setVoiceProcessingEnabled:NO error:NULL];
        [player release];
        [engine release];
    }
}

static int fail_start(AVAudioEngine *engine, char *error, int capacity, const char *reason) {
    tl_copy(error, (size_t)capacity, reason);
    [engine release];
    return 0;
}

// Builds an engine for input, output or both, and hands it over once it runs.
static int start(int microphone, BOOL playback, BOOL offline, char *error, int capacity) {
    if (gAudioLock == nil) {
        gAudioLock = [[NSLock alloc] init];
        gRecorded = [[NSMutableData alloc] init];
    }
    tl_audio_stop();
    AVAudioEngine *engine = [[AVAudioEngine alloc] init];
    NSError *failure = nil;
    BOOL cancels_echo = YES;
    if (offline && ![engine enableManualRenderingMode:AVAudioEngineManualRenderingModeOffline
                                               format:play_format()
                                    maximumFrameCount:4096
                                                error:&failure]) {
        return fail_start(engine, error, capacity, failure.localizedDescription.UTF8String);
    }
    if (microphone) {
        if (playback) cancels_echo = [engine.inputNode setVoiceProcessingEnabled:YES error:NULL];
        AVAudioFormat *format = [engine.inputNode outputFormatForBus:0];
        if (format.sampleRate <= 0 || format.channelCount == 0) {
            return fail_start(engine, error, capacity, "there is no microphone");
        }
        // Echo cancellation can deliver many channels; the first is the cleaned-up one.
        AVAudioFormat *wanted = [[[AVAudioFormat alloc] initWithCommonFormat:AVAudioPCMFormatInt16
                                                                  sampleRate:TL_AUDIO_RATE
                                                                    channels:1
                                                                 interleaved:YES] autorelease];
        AVAudioConverter *converter = [[[AVAudioConverter alloc] initFromFormat:format toFormat:wanted] autorelease];
        if (converter == nil) return fail_start(engine, error, capacity, "the microphone's format isn't supported");
        converter.channelMap = @[ @0 ];
        [engine.inputNode installTapOnBus:0
                               bufferSize:(AVAudioFrameCount)(format.sampleRate / 50)
                                   format:format
                                    block:^(AVAudioPCMBuffer *buffer, AVAudioTime *when) {
                                        @autoreleasepool {
                                            record(buffer, converter);
                                        }
                                    }];
    }
    AVAudioPlayerNode *player = nil;
    if (playback) {
        player = [[AVAudioPlayerNode alloc] init];
        [engine attachNode:player];
        [engine connect:player to:engine.mainMixerNode format:play_format()];
    }
    [engine prepare];
    if (![engine startAndReturnError:&failure]) {
        if (microphone) [engine.inputNode removeTapOnBus:0];
        [player release];
        return fail_start(engine, error, capacity, failure.localizedDescription.UTF8String);
    }
    [player play];
    [gAudioLock lock];
    gAudio = engine;
    gPlayer = player;
    gRecords = microphone ? YES : NO;
    [gAudioLock unlock];
    return cancels_echo ? 1 : 2;
}

int tl_audio_start(int microphone, int playback, char *error, int capacity) {
    @autoreleasepool {
        if (microphone && !tl_ask_for_microphone()) {
            tl_copy(error, (size_t)capacity, "macOS hasn't granted Microphone access to the app that started toolazy");
            return 0;
        }
        return start(microphone, playback, NO, error, capacity);
    }
}

int tl_audio_start_offline(void) {
    @autoreleasepool {
        char ignored[8];
        return start(0, YES, YES, ignored, sizeof ignored);
    }
}

int tl_audio_read(int16_t *out, int capacity) {
    if (gAudioLock == nil || out == NULL || capacity <= 0) return 0;
    [gAudioLock lock];
    // Plugging in headphones stops the engine; starting it again is enough.
    if (gAudio != nil && gRecords && !gAudio.running && [gAudio startAndReturnError:NULL]) [gPlayer play];
    NSUInteger bytes = MIN(gRecorded.length, (NSUInteger)capacity * sizeof(int16_t));
    memcpy(out, gRecorded.bytes, bytes);
    [gRecorded replaceBytesInRange:NSMakeRange(0, bytes) withBytes:NULL length:0];
    [gAudioLock unlock];
    return (int)(bytes / sizeof(int16_t));
}

void tl_audio_play(const int16_t *samples, int count) {
    if (gAudioLock == nil || samples == NULL) return;
    @autoreleasepool {
        [gAudioLock lock];
        AVAudioPlayerNode *player = [[gPlayer retain] autorelease];
        NSUInteger flush = gFlush;
        if (player != nil) gQueuedSamples += count;
        [gAudioLock unlock];
        if (player == nil) return;
        for (int at = 0; at < count; at += kPiece) {
            AVAudioFrameCount length = (AVAudioFrameCount)MIN(kPiece, count - at);
            AVAudioPCMBuffer *piece = [[[AVAudioPCMBuffer alloc] initWithPCMFormat:play_format()
                                                                     frameCapacity:length] autorelease];
            piece.frameLength = length;
            for (AVAudioFrameCount index = 0; index < length; index++) {
                piece.floatChannelData[0][index] = samples[at + (int)index] / 32768.0f;
            }
            [player scheduleBuffer:piece
                completionCallbackType:AVAudioPlayerNodeCompletionDataPlayedBack
                     completionHandler:^(AVAudioPlayerNodeCompletionCallbackType type) {
                         [gAudioLock lock];
                         if (flush == gFlush) gPlayed += length;
                         [gAudioLock unlock];
                     }];
        }
    }
}

void tl_audio_position(int64_t *played, int64_t *queued) {
    *played = *queued = 0;
    if (gAudioLock == nil) return;
    [gAudioLock lock];
    *played = gPlayed;
    *queued = gQueuedSamples;
    [gAudioLock unlock];
}

void tl_audio_flush(void) {
    if (gAudioLock == nil) return;
    @autoreleasepool {
        [gAudioLock lock];
        AVAudioPlayerNode *player = [[gPlayer retain] autorelease];
        gFlush++;
        gPlayed = gQueuedSamples = 0;
        [gAudioLock unlock];
        // Not while holding the lock: this waits for handlers that want it.
        [player stop];
        [player play];
    }
}

int tl_audio_render(int16_t *out, int count) {
    @autoreleasepool {
        AVAudioPCMBuffer *buffer = [[[AVAudioPCMBuffer alloc] initWithPCMFormat:play_format()
                                                                  frameCapacity:4096] autorelease];
        for (int at = 0; at < count; at += (int)buffer.frameLength) {
            AVAudioFrameCount wanted = (AVAudioFrameCount)MIN(4096, count - at);
            AVAudioEngineManualRenderingStatus status = [gAudio renderOffline:wanted toBuffer:buffer error:NULL];
            if (status != AVAudioEngineManualRenderingStatusSuccess || buffer.frameLength == 0) return 0;
            for (AVAudioFrameCount index = 0; index < buffer.frameLength; index++) {
                out[at + (int)index] = (int16_t)(MAX(-1, MIN(1, buffer.floatChannelData[0][index])) * 32767);
            }
        }
        return 1;
    }
}
