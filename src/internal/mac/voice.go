package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

import (
	"errors"
	"time"
	"unsafe"
)

// StartListening asks for permission if needed, then hears the person through the
// microphone. echoes means it may hear our own voice too.
func StartListening() (echoes bool, err error) {
	var reason [errorMax]C.char
	switch C.tl_voice_start(&reason[0], errorMax) {
	case 0:
		return false, errors.New(C.GoString(&reason[0]))
	case 2:
		return true, nil
	}
	return false, nil
}

// Heard is what the person has said since NextUtterance, and when that last grew.
func Heard() (string, time.Time) {
	var text [C.TL_VALUE_MAX]C.char
	at := C.tl_voice_heard(&text[0], C.int(len(text)))
	return C.GoString(&text[0]), time.UnixMicro(int64(at * 1e6))
}

// NextUtterance forgets what was heard and starts again.
func NextUtterance() { C.tl_voice_next() }

// ListeningProblem says why listening stopped working, or nil.
func ListeningProblem() error {
	var reason [errorMax]C.char
	C.tl_voice_problem(&reason[0], errorMax)
	if reason[0] == 0 {
		return nil
	}
	return errors.New(C.GoString(&reason[0]))
}

// StopListening turns the microphone off.
func StopListening() { C.tl_voice_stop() }

// VoiceLevel is how loud the microphone is now, from 0 to 1.
func VoiceLevel() float64 { return float64(C.tl_voice_level()) }

// Consent is whether the person lets us use something.
type Consent int

const (
	NotAsked Consent = iota
	Refused
	Granted
)

func (c Consent) String() string {
	return [...]string{"not asked yet", "DENIED", "granted"}[c]
}

// MicrophoneConsent and SpeechConsent look without asking the person.
func MicrophoneConsent() Consent { return Consent(C.tl_microphone_permission()) }
func SpeechConsent() Consent     { return Consent(C.tl_speech_permission()) }

// Say speaks text aloud after anything already being said. It returns at once,
// with a number for SpeechPosition.
func Say(text string) int { return SayAt(text, 1) }

// SayAt is Say with a volume from 0 to 1.
func SayAt(text string, volume float64) int {
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	return int(C.tl_say(cText, C.double(volume)))
}

// PrepareSpeech loads the voice, so the first words come quickly.
func PrepareSpeech() { C.tl_say_prepare() }

// Hush stops speaking. Saying reports whether we still are.
func Hush()        { C.tl_say_stop() }
func Saying() bool { return C.tl_saying() != 0 }

// SpeechPosition is which Say is being spoken, or was last, and how many of its
// characters have been, roughly: emoji count twice.
func SpeechPosition() (number, characters int) {
	var cNumber, units C.int
	C.tl_say_position(&cNumber, &units)
	return int(cNumber), int(units)
}
