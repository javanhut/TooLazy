//go:build darwin

package avatar

import (
	"errors"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/session"
	"toolazy/src/internal/voice"
	"toolazy/src/internal/voice/voicetest"
)

// TestWidgetMicrophone covers what its button does, and that the state it shows is
// the microphone's own.
func TestWidgetMicrophone(t *testing.T) {
	control := session.New(nil)
	ear := &voicetest.Ear{}
	sloth := &Avatar{Session: control, Voice: &voice.Voice{Ear: ear, Mouth: &voicetest.Mouth{}, Session: control}}
	look := func() mac.Widget { return sloth.widget(time.Now()) }
	if got := look(); got.Mood != mac.Asleep || got.Microphone {
		t.Errorf("at first: %+v", got)
	}
	ear.Fails = errors.New("macOS hasn't granted Microphone access")
	sloth.ToggleMicrophone()
	if got := look(); got.Microphone || !strings.Contains(got.Caption, "macOS hasn't granted") {
		t.Errorf("without permission: %+v", got)
	}
	ear.Fails = nil
	sloth.ToggleMicrophone()
	if got := look(); got.Mood != mac.Listening || !got.Microphone || got.Level != 0.5 || !ear.On {
		t.Errorf("after pressing it: %+v", got)
	}
	control.Add("work")
	control.Next()
	control.Doing(session.Acting)
	if got := look(); got.Mood != mac.Acting || !got.Microphone || !got.Working {
		t.Errorf("while working: %+v", got)
	}
	control.Pause()
	if got := sloth.widget(time.Now().Add(time.Minute)); !strings.Contains(got.Caption, "resume") {
		t.Errorf("missing voice instructions while paused: %+v", got)
	}
	if got := look(); got.Mood != mac.Paused || !got.Microphone {
		t.Errorf("paused: %+v", got)
	}
	control.Resume()
	sloth.ToggleMicrophone()
	if got := look(); got.Microphone || ear.On {
		t.Errorf("after pressing it again: %+v", got)
	}
	control.Done()
	if got := look(); got.Mood != mac.Asleep {
		t.Errorf("at the end: %+v", got)
	}
}

func TestCaptionKeepsLinesAndTheNewestWords(t *testing.T) {
	sloth := &Avatar{Session: session.New(nil)}
	look := func() string { return sloth.widget(time.Now()).Caption }
	sloth.Caption("Two notes:\n\n-  Shopping\n- Work ideas\n")
	if got := look(); got != "Two notes:\n- Shopping\n- Work ideas" {
		t.Errorf("got %q", got)
	}
	sloth.Caption(strings.Repeat("old ", 400) + "new")
	if got := look(); len([]rune(got)) != 1000 || !strings.HasSuffix(got, "new") {
		t.Errorf("%d characters, ending in %q", len([]rune(got)), got[len(got)-10:])
	}
	sloth.Caption("")
	if got := look(); got != "" {
		t.Errorf("didn't go away: %q", got)
	}
}

// TestHeardCue shows the person they were heard as soon as they stop talking,
// before what they said is a task.
func TestHeardCue(t *testing.T) {
	control := session.New(nil)
	ear := &voicetest.Ear{}
	sloth := &Avatar{Session: control, Voice: &voice.Voice{Ear: ear, Mouth: &voicetest.Mouth{}, Session: control}}
	sloth.SetMicrophone(true)
	sloth.mu.Lock()
	sloth.until = time.Time{} // the caption about the microphone is gone
	sloth.mu.Unlock()
	ear.Hear("Open Notes", time.Now())
	if got := sloth.widget(time.Now()); got.Mood != mac.Listening {
		t.Errorf("while talking: %+v", got)
	}
	ear.Hear("Open Notes", time.Now().Add(-400*time.Millisecond))
	if got := sloth.widget(time.Now()); got.Mood != mac.Thinking || got.Caption != "…" {
		t.Errorf("after talking: %+v", got)
	}
	sloth.Caption("Opened Notes.")
	if got := sloth.widget(time.Now()); got.Caption != "Opened Notes." {
		t.Errorf("the cue hid an answer: %+v", got)
	}
	ear.Next()
	if got := sloth.widget(time.Now().Add(time.Minute)); got.Mood != mac.Listening || got.Caption != "" {
		t.Errorf("after it was taken: %+v", got)
	}
}
