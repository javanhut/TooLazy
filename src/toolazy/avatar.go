package main

import (
	"sync"
	"time"

	"toolazy/src/internal/mac"
)

// avatar is the sloth on the screen: it shows what the session and the voice are
// up to.
type avatar struct {
	session *Session
	voice   *Voice // nil if there's nobody to talk to, as when another app is in charge

	mu      sync.Mutex
	caption string
	until   time.Time
}

// Caption shows a text beside it for long enough to read.
func (a *avatar) Caption(text string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	text = clipped(oneLine(text), 160)
	a.caption, a.until = text, time.Now().Add(2*time.Second+time.Duration(len(text))*60*time.Millisecond)
}

// widget is what it looks like now.
func (a *avatar) widget(now time.Time) mac.Widget {
	doing, working, paused := a.session.Now()
	shown := mac.Widget{Working: working || doing == acting || doing == asking, Paused: paused}
	a.mu.Lock()
	if now.Before(a.until) {
		shown.Caption = a.caption
	}
	a.mu.Unlock()
	speaking := false
	if a.voice != nil {
		if shown.Microphone = a.voice.Listening(); shown.Microphone {
			shown.Level = a.voice.ear.Level()
		}
		speaking = a.voice.mouth.Saying()
	}
	switch {
	case paused:
		shown.Mood = mac.Paused
	case doing == asking:
		shown.Mood, shown.Caption = mac.Asking, "May I? Please answer my question."
	case doing == acting:
		shown.Mood = mac.Acting
	case speaking:
		shown.Mood = mac.Speaking
	case doing == thinking:
		shown.Mood = mac.Thinking
	case shown.Microphone:
		shown.Mood = mac.Listening
	}
	return shown
}

// run keeps the screen up to date for as long as the program runs.
func (a *avatar) run(show func(mac.Widget)) {
	for last := (mac.Widget{Mood: -1}); ; pause(80) {
		if now := a.widget(time.Now()); now != last {
			show(now)
			last = now
		}
	}
}

// toggleMicrophone is what pressing its microphone does.
func (a *avatar) toggleMicrophone() {
	if a.voice == nil {
		return
	}
	on := !a.voice.Listening()
	if on {
		a.Caption("One moment…")
	}
	err := a.voice.SetListening(on)
	switch {
	case err != nil:
		logf("Couldn't start listening: %v.", err)
		a.Caption("I can't listen: " + err.Error())
	case on:
		a.Caption("I'm listening. What should I do?")
	default:
		a.Caption("The microphone is off.")
	}
}
