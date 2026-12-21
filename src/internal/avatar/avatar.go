//go:build darwin

// Package avatar is the sloth on the screen that shows what TooLazy is up to.
package avatar

import (
	"strings"
	"sync"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
	"toolazy/src/internal/voice"
)

// Avatar is the sloth on the screen: it shows what the session and the voice are
// up to.
type Avatar struct {
	Session *session.Session
	Voice   *voice.Voice // nil if there's nobody to talk to, as when another app is in charge

	// Apply shows captions with a look from now on, or says why it can't, as for
	// a font that isn't installed. Keep remembers it for next time. Either may be nil.
	Apply func(Look) error
	Keep  func(Look) error

	mu      sync.Mutex
	caption string
	until   time.Time
	look    Look
}

// Caption shows a text in the middle of the screen for long enough to read.
func (a *Avatar) Caption(text string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if line = phrase.OneLine(line); line != "" {
			lines = append(lines, line)
		}
	}
	text = strings.Join(lines, "\n")
	// Keep the newest words visible while an answer streams.
	if runes := []rune(text); len(runes) > 1000 {
		text = "…" + string(runes[len(runes)-999:])
	}
	a.caption, a.until = text, time.Now().Add(2*time.Second+min(40*time.Second, time.Duration(len([]rune(text)))*60*time.Millisecond))
}

// widget is what it looks like now.
func (a *Avatar) widget(now time.Time) mac.Widget {
	doing, working, paused := a.Session.Now()
	shown := mac.Widget{Working: working || doing == session.Acting || doing == session.Asking || doing == session.Handing, Paused: paused}
	a.mu.Lock()
	if now.Before(a.until) {
		shown.Caption = a.caption
	}
	a.mu.Unlock()
	speaking, heard := false, false
	if a.Voice != nil {
		if shown.Microphone = a.Voice.Listening(); shown.Microphone {
			shown.Level = a.Voice.Ear.Level()
		}
		speaking, heard = a.Voice.Mouth.Saying(), a.Voice.Considering()
	}
	switch {
	case paused:
		shown.Mood = mac.Paused
		if shown.Microphone && shown.Caption == "" {
			shown.Caption = "Paused. Say “resume” to continue or “stop” to clear the queue."
		}
	case doing == session.Asking:
		shown.Mood, shown.Caption = mac.Asking, "May I? Please answer my question."
	case doing == session.Handing:
		shown.Mood = mac.Asking // what's needed was said, and is beside it
	case doing == session.Acting:
		shown.Mood = mac.Acting
	case speaking:
		shown.Mood = mac.Speaking
	case doing == session.Thinking:
		shown.Mood = mac.Thinking
	case heard:
		// From the moment the person stops talking, not once it's transcribed.
		shown.Mood = mac.Thinking
		if shown.Caption == "" {
			shown.Caption = "…"
		}
	case shown.Microphone:
		shown.Mood = mac.Listening
	}
	return shown
}

// Run keeps the screen up to date for as long as the program runs.
func (a *Avatar) Run(show func(mac.Widget)) {
	for last := (mac.Widget{Mood: -1}); ; time.Sleep(33 * time.Millisecond) {
		if now := a.widget(time.Now()); now != last {
			show(now)
			last = now
		}
	}
}

// ToggleMicrophone is what pressing its microphone does.
func (a *Avatar) ToggleMicrophone() {
	if a.Voice == nil {
		return
	}
	a.SetMicrophone(!a.Voice.Listening())
}

// SetMicrophone turns listening on or off, and says so. It may have to wait for the
// person's permission.
func (a *Avatar) SetMicrophone(on bool) {
	if a.Voice == nil || on == a.Voice.Listening() {
		return
	}
	if on {
		a.Caption("One moment…")
	}
	err := a.Voice.SetListening(on)
	switch {
	case err != nil:
		notice.Logf("Couldn't start listening: %v.", err)
		a.Caption("I can't listen: " + err.Error())
	case on:
		a.Caption("Microphone on. What should I do?")
	default:
		a.Caption("The microphone is off.")
	}
}
