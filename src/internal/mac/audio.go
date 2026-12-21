//go:build darwin

package mac

import "errors"

// AudioRate is how many samples a second all raw audio has. It's one channel.
const AudioRate = TL_AUDIO_RATE

// StartAudio starts the requested input and output. echoes means the microphone
// may pick up what's played. Starting again replaces the first.
func StartAudio(microphone, playback bool) (echoes bool, err error) {
	var reason [errorMax]byte
	switch nativeAudioStart(flag(microphone), flag(playback), &reason[0], errorMax) {
	case 0:
		return false, errors.New(fromHost(&reason[0]))
	case 2:
		return true, nil
	}
	return false, nil
}

// StopAudio stops both, and turns the microphone off.
func StopAudio() { nativeAudioStop() }

// Record takes what was recorded since the last call, as much as fits.
func Record(samples []int16) int {
	if len(samples) == 0 {
		return 0
	}
	return int(nativeAudioRead((*int16)(&samples[0]), int32(len(samples))))
}

// Play queues samples.
func Play(samples []int16) {
	if len(samples) > 0 {
		nativeAudioPlay((*int16)(&samples[0]), int32(len(samples)))
	}
}

// Playback is how many of the samples queued since the last Flush have really been
// heard, and how many were queued.
func Playback() (played, queued int64) {
	var cPlayed, cQueued int64
	nativeAudioPosition(&cPlayed, &cQueued)
	return int64(cPlayed), int64(cQueued)
}

// Flush stops playing and forgets what's queued.
func Flush() { nativeAudioFlush() }

// StartOfflineAudio plays into memory, for RenderAudio to collect.
func StartOfflineAudio() bool { return nativeAudioStartOffline() != 0 }

// RenderAudio returns the next count samples the loudspeaker would have got.
func RenderAudio(count int) []int16 {
	samples := make([]int16, count)
	if nativeAudioRender((*int16)(&samples[0]), int32(count)) == 0 {
		return nil
	}
	return samples
}
