package main

import (
	"fmt"
	"strings"
	"time"

	"toolazy/src/internal/mac"
)

// permission is something macOS lets only the person allow.
type permission struct {
	name string // as System Settings calls it
	why  string
	page string // of Privacy & Security
	// restart is whether a running app only gets it once it's opened again.
	restart bool
}

var (
	accessibility = permission{"Accessibility", "read the interface, click and type", "Accessibility", false}
	recording     = permission{"Screen Recording", "see the screen", "ScreenCapture", true}
	microphone    = permission{"Microphone", "hear you", "Microphone", false}
	recognition   = permission{"Speech Recognition", "turn what you say into text, on this Mac", "SpeechRecognition", false}

	toAct    = []permission{accessibility, recording}
	toListen = []permission{microphone, recognition}
)

// privacy is macOS's side of permissions.
type privacy interface {
	State(permission) mac.Consent
	// Ask has macOS ask the person, and returns at once.
	Ask(permission)
	// Settings shows the person where to change it.
	Settings(permission)
	// Launcher is the app the permissions go to, or "".
	Launcher() string
}

type macPrivacy struct{}

func (macPrivacy) State(wanted permission) mac.Consent {
	// For these two macOS only says whether it's allowed.
	simple := func(allowed bool) mac.Consent {
		if allowed {
			return mac.Granted
		}
		return mac.NotAsked
	}
	switch wanted {
	case accessibility:
		return simple(mac.CanUseAccessibility())
	case recording:
		return simple(mac.CanRecordScreen())
	case microphone:
		return mac.MicrophoneConsent()
	default:
		return mac.SpeechConsent()
	}
}

func (macPrivacy) Ask(wanted permission) {
	switch wanted {
	case accessibility:
		mac.RequestAccessibility()
	case recording:
		mac.RequestScreenRecording()
	case microphone:
		mac.RequestMicrophone()
	case recognition:
		mac.RequestSpeech()
	}
}

func (macPrivacy) Settings(wanted permission) { mac.OpenPrivacySettings(wanted.page) }
func (macPrivacy) Launcher() string           { return mac.Launcher() }

// setUp walks the person through the permissions that are missing, one question at
// a time, and reports whether all are there. It can only ask: macOS takes the
// answer from the person alone. patience is how long to wait for each; half of it
// without an answer, it opens System Settings at the right page.
func setUp(on privacy, needed []permission, patience time.Duration, say func(string)) bool {
	var missing []permission
	for _, wanted := range needed {
		if on.State(wanted) != mac.Granted {
			missing = append(missing, wanted)
		}
	}
	if len(missing) == 0 {
		return true
	}
	launcher := orElse(on.Launcher(), "the app that started toolazy")
	names := make([]string, len(missing))
	for index, wanted := range missing {
		names[index] = wanted.name
	}
	say(fmt.Sprintf("TooLazy needs your permission for %s. macOS asks about %s, because it gives these to the app that starts toolazy. "+
		"Everything else you start from %s gets them too.", strings.Join(names, " and "), launcher, launcher))
	for _, wanted := range missing {
		if !obtain(on, wanted, launcher, patience, say) {
			return false // one thing at a time
		}
	}
	say("All set.")
	return true
}

func obtain(on privacy, wanted permission, launcher string, patience time.Duration, say func(string)) bool {
	before := on.State(wanted)
	say(fmt.Sprintf("%s, to %s: choose Open System Settings or Allow in the question from macOS, and turn on %s.", wanted.name, wanted.why, launcher))
	shown := before == mac.Refused // macOS doesn't ask twice
	if shown {
		on.Settings(wanted)
	} else {
		on.Ask(wanted)
	}
	for began := time.Now(); time.Since(began) < patience; time.Sleep(min(patience/20, 500*time.Millisecond)) {
		if on.State(wanted) == mac.Granted {
			say(wanted.name + " is on.")
			return true
		}
		if !shown && time.Since(began) > patience/2 {
			shown = true
			on.Settings(wanted)
			say(fmt.Sprintf("System Settings is open at the right page. Turn on %s there.", launcher))
		}
	}
	text := fmt.Sprintf("%s is still off. Turn on %s in System Settings > Privacy & Security > %s", wanted.name, launcher, wanted.name)
	if wanted.restart {
		text += fmt.Sprintf(". If it's on already, quit and reopen %s, because macOS only tells apps when they start", launcher)
	}
	say(text + ". Then try again.")
	return false
}
