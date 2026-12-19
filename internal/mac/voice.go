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

// Say speaks text aloud after anything already being said, and returns at once.
func Say(text string) {
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	C.tl_say(cText)
}

// Hush stops speaking. Saying reports whether we still are.
func Hush()        { C.tl_say_stop() }
func Saying() bool { return C.tl_saying() != 0 }
