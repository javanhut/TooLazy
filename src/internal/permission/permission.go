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
	// list is whether System Settings has a list for it that takes an app dragged
	// there. The others only come from macOS's own question.
	list bool
}

var (
	Accessibility = Permission{"Accessibility", "read the interface, click and type", "Accessibility", false, true}
	Recording     = Permission{"Screen Recording", "see the screen", "ScreenCapture", true, true}
	Microphone    = Permission{"Microphone", "hear you", "Microphone", false, false}
	Recognition   = Permission{"Speech Recognition", "turn what you say into text, on this Mac", "SpeechRecognition", false, false}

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
	// Offer shows TooLazy's icon, to drag into the list in System Settings, until
	// Withdraw.
	Offer(Permission)
	Withdraw()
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

func (Mac) Offer(wanted Permission) {
	mac.ShowDragHelper(fmt.Sprintf("Drop the icon into %s in System Settings, so TooLazy can %s. macOS may ask for your password.", wanted.Name, wanted.Why))
}

func (Mac) Withdraw() { mac.HideDragHelper() }

func (Mac) Launcher() string {
	if mac.Itself() {
		return Itself
	}
	return mac.Launcher()
}

// SetUp walks the person through the permissions that are missing, one question at
// a time, and reports whether all are there. It can only ask: macOS takes the
// answer from the person alone. The installed app opens System Settings at the right
// page, and gives the person its icon to drag there. Otherwise macOS asks, and System
// Settings opens after half of patience, which is how long to wait for each.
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
	// A terminal may lack the usage descriptions macOS requires. Asking
	// under that identity can terminate the process before Go gets an error.
	if (wanted == Microphone || wanted == Recognition) && launcher != Itself && on.State(wanted) == mac.NotAsked {
		say("To request voice permissions, use imlazy run or install TooLazy.app and run toolazy run --voice.")
		return false
	}
	drag := wanted.list && launcher == Itself
	shown := drag || on.State(wanted) == mac.Refused // macOS doesn't ask twice
	if drag {
		say(fmt.Sprintf("%s, to %s: drag the TooLazy icon into the list in System Settings. If TooLazy is there already, turn it on.", wanted.Name, wanted.Why))
		on.Settings(wanted)
		on.Offer(wanted)
		defer on.Withdraw()
	} else {
		say(fmt.Sprintf("%s, to %s: choose Open System Settings or Allow in the question from macOS, and turn on %s.", wanted.Name, wanted.Why, launcher))
		if shown {
			on.Settings(wanted)
		} else {
			on.Ask(wanted)
		}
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
	if drag {
		text += ", or add it there with the + button"
	}
	if wanted.restart && launcher == Itself {
		text += ". If it's on already, just run toolazy again, because macOS only tells apps when they start"
	} else if wanted.restart {
		text += fmt.Sprintf(". If it's on already, quit and reopen %s, because macOS only tells apps when they start", launcher)
	}
	say(text + ". Then try again.")
	return false
}
