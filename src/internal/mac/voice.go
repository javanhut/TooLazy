package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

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

// MicrophoneConsent checks access without prompting.
func MicrophoneConsent() Consent { return Consent(C.tl_microphone_permission()) }
