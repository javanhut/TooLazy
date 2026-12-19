// Internal helpers shared by the .m files. Objective-C is allowed here.
#ifndef TOOLAZY_INTERNAL_H
#define TOOLAZY_INTERNAL_H

#import <Foundation/Foundation.h>

#include "mac.h"

// Stamped on every event we post, so the event tap can tell the AI's input from
// the person's.
static const int64_t tl_input_marker = 0x746F6F6C617ALL;

// Runs work on the main thread and waits for it, unless it is already there.
// The main thread must never call this in a way that waits on a Go goroutine.
void tl_on_main(dispatch_block_t work);

// Absolute time as seconds since 1970, matching Go's time.Time.
double tl_now(void);

// Copies a Go string into a fixed buffer, truncating safely. Always terminates.
void tl_copy(char *destination, size_t capacity, const char *source);

// Passes on something the person chose, to be collected with tl_status_poll.
void tl_choose(int command, NSString *text);

// Has macOS ask for the microphone if it hasn't yet, and waits for the answer.
BOOL tl_ask_for_microphone(void);

// How loud samples are, from 0 to 1, on a scale that suits a meter.
double tl_loudness(const float *samples, NSUInteger count, NSUInteger stride);

#endif  // TOOLAZY_INTERNAL_H
