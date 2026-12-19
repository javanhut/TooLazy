package mac

// #include "mac.h"
import "C"

import "errors"

// AudioRate is how many samples a second all raw audio has. It's one channel.
const AudioRate = C.TL_AUDIO_RATE

// StartAudio starts the requested input and output. echoes means the microphone
// may pick up what's played. Starting again replaces the first.
func StartAudio(microphone, playback bool) (echoes bool, err error) {
	var reason [errorMax]C.char
	switch C.tl_audio_start(flag(microphone), flag(playback), &reason[0], errorMax) {
	case 0:
		return false, errors.New(C.GoString(&reason[0]))
	case 2:
		return true, nil
	}
	return false, nil
}

// StopAudio stops both, and turns the microphone off.
func StopAudio() { C.tl_audio_stop() }

// Record takes what was recorded since the last call, as much as fits.
func Record(samples []int16) int {
	if len(samples) == 0 {
		return 0
	}
	return int(C.tl_audio_read((*C.int16_t)(&samples[0]), C.int(len(samples))))
}

// Play queues samples.
func Play(samples []int16) {
	if len(samples) > 0 {
		C.tl_audio_play((*C.int16_t)(&samples[0]), C.int(len(samples)))
	}
}

// Playback is how many of the samples queued since the last Flush have really been
// heard, and how many were queued.
func Playback() (played, queued int64) {
	var cPlayed, cQueued C.int64_t
	C.tl_audio_position(&cPlayed, &cQueued)
	return int64(cPlayed), int64(cQueued)
}

// Flush stops playing and forgets what's queued.
func Flush() { C.tl_audio_flush() }

// StartOfflineAudio plays into memory, for RenderAudio to collect.
func StartOfflineAudio() bool { return C.tl_audio_start_offline() != 0 }

// RenderAudio returns the next count samples the loudspeaker would have got.
func RenderAudio(count int) []int16 {
	samples := make([]int16, count)
	if C.tl_audio_render((*C.int16_t)(&samples[0]), C.int(count)) == 0 {
		return nil
	}
	return samples
}
