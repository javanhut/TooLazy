// Package permission walks the person through what macOS lets only them allow.
package permission

import (
	"fmt"
	"strings"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/phrase"
)

// Permission is something macOS lets only the person allow.
type Permission struct {
	Name string // as System Settings calls it
	Why  string
	page string // of Privacy & Security
	// restart is whether a running app only gets it once it's opened again.
	restart bool
}

var (
	Accessibility = Permission{"Accessibility", "read the interface, click and type", "Accessibility", false}
	Recording     = Permission{"Screen Recording", "see the screen", "ScreenCapture", true}
	Microphone    = Permission{"Microphone", "hear you", "Microphone", false}
	Recognition   = Permission{"Speech Recognition", "turn what you say into text, on this Mac", "SpeechRecognition", false}

	// ToAct is needed to do anything at all. ToSee is only for pictures, so it's
	// asked for once one is needed.
	ToAct    = []Permission{Accessibility}
	ToSee    = []Permission{Recording}
	ToListen = []Permission{Microphone, Recognition}
)

// Itself is the Launcher when TooLazy has permissions of its own.
const Itself = "TooLazy"

// privacy is macOS's side of permissions.
type privacy interface {
	State(Permission) mac.Consent
	// Ask has macOS ask the person, and returns at once.
	Ask(Permission)
	// Settings shows the person where to change it.
	Settings(Permission)
	// Launcher is the app the permissions go to: Itself, the app that started it, or
	// "" if that's unknown.
	Launcher() string
}

type Mac struct{}

func (Mac) State(wanted Permission) mac.Consent {
	// For these two macOS only says whether it's allowed.
	simple := func(allowed bool) mac.Consent {
		if allowed {
			return mac.Granted
		}
		return mac.NotAsked
	}
	switch wanted {
	case Accessibility:
		return simple(mac.CanUseAccessibility())
	case Recording:
		return simple(mac.CanRecordScreen())
	case Microphone:
		return mac.MicrophoneConsent()
	default:
		return mac.SpeechConsent()
	}
}

func (Mac) Ask(wanted Permission) {
	switch wanted {
	case Accessibility:
		mac.RequestAccessibility()
	case Recording:
		mac.RequestScreenRecording()
	case Microphone:
		mac.RequestMicrophone()
	case Recognition:
		mac.RequestSpeech()
	}
}

func (Mac) Settings(wanted Permission) { mac.OpenPrivacySettings(wanted.page) }

func (Mac) Launcher() string {
	if mac.Itself() {
		return Itself
	}
	return mac.Launcher()
}

// SetUp walks the person through the permissions that are missing, one question at
// a time, and reports whether all are there. It can only ask: macOS takes the
// answer from the person alone. patience is how long to wait for each; half of it
// without an answer, it opens System Settings at the right page.
func SetUp(on privacy, needed []Permission, patience time.Duration, say func(string)) bool {
	var missing []Permission
	for _, wanted := range needed {
		if on.State(wanted) != mac.Granted {
			missing = append(missing, wanted)
		}
	}
	if len(missing) == 0 {
		return true
	}
	launcher := phrase.OrElse(on.Launcher(), "the app that started toolazy")
	names := make([]string, len(missing))
	for index, wanted := range missing {
		names[index] = wanted.Name
	}
	intro := fmt.Sprintf("TooLazy needs your permission for %s.", strings.Join(names, " and "))
	if launcher != Itself {
		intro += fmt.Sprintf(" macOS asks about %s, because it gives these to the app that starts toolazy. "+
			"Everything else you start from %s gets them too. Install TooLazy as an app to avoid that (see the README).", launcher, launcher)
	}
	say(intro)
	for _, wanted := range missing {
		if !obtain(on, wanted, launcher, patience, say) {
			return false // one thing at a time
		}
	}
	say("All set.")
	return true
}

func obtain(on privacy, wanted Permission, launcher string, patience time.Duration, say func(string)) bool {
	before := on.State(wanted)
	say(fmt.Sprintf("%s, to %s: choose Open System Settings or Allow in the question from macOS, and turn on %s.", wanted.Name, wanted.Why, launcher))
	shown := before == mac.Refused // macOS doesn't ask twice
	if shown {
		on.Settings(wanted)
	} else {
		on.Ask(wanted)
	}
	for began := time.Now(); time.Since(began) < patience; time.Sleep(min(patience/20, 500*time.Millisecond)) {
		if on.State(wanted) == mac.Granted {
			say(wanted.Name + " is on.")
			return true
		}
		if !shown && time.Since(began) > patience/2 {
			shown = true
			on.Settings(wanted)
			say(fmt.Sprintf("System Settings is open at the right page. Turn on %s there.", launcher))
		}
	}
	text := fmt.Sprintf("%s is still off. Turn on %s in System Settings > Privacy & Security > %s", wanted.Name, launcher, wanted.Name)
	if wanted.restart && launcher == Itself {
		text += ". If it's on already, just run toolazy again, because macOS only tells apps when they start"
	} else if wanted.restart {
		text += fmt.Sprintf(". If it's on already, quit and reopen %s, because macOS only tells apps when they start", launcher)
	}
	say(text + ". Then try again.")
	return false
}
