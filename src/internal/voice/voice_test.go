//go:build darwin

package voice

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
	"toolazy/src/internal/voice/voicetest"
)

func TestVoice(t *testing.T) {
	now := time.Now()
	for name, test := range map[string]struct {
		heard  string
		quiet  time.Duration
		saying string
		echoes bool

		queue  []string
		paused bool
		hushed bool
	}{
		"mid-sentence":        {heard: "open the", quiet: 400 * time.Millisecond},
		"a task":              {heard: "Open the calendar", quiet: time.Second, queue: []string{"Open the calendar"}},
		"a command at once":   {heard: "Pause, please.", quiet: 300 * time.Millisecond, paused: true},
		"not a command":       {heard: "pause the music", quiet: time.Second, queue: []string{"pause the music"}},
		"talking over it":     {heard: "no the other", quiet: 0, saying: "I opened the calendar", hushed: true},
		"its own voice":       {heard: "I opened the", quiet: time.Second, saying: "I opened the calendar."},
		"no echo cancelling":  {heard: "something misheard", quiet: time.Second, saying: "I opened it", echoes: true},
		"command through any": {heard: "pause", quiet: 300 * time.Millisecond, saying: "I opened it", echoes: true, paused: true, hushed: true},
	} {
		ear, mouth := &voicetest.Ear{Text: test.heard, At: now.Add(-test.quiet)}, &voicetest.Mouth{}
		session := session.New(nil)
		voice := &Voice{Ear: ear, Mouth: mouth, Session: session, echoes: test.echoes, AloudAlways: true}
		if test.saying != "" {
			voice.Say(test.saying)
		}
		voice.listen(now)
		if got := session.Waiting(); !reflect.DeepEqual(got, test.queue) && len(got)+len(test.queue) > 0 {
			t.Errorf("%s: queue %q", name, got)
		}
		if paused := session.Check() != nil; paused != test.paused || mouth.Hushed != test.hushed {
			t.Errorf("%s: paused %v, hushed %v", name, paused, mouth.Hushed)
		}
	}
}

func TestVoiceStopsATask(t *testing.T) {
	session := session.New(nil)
	session.Add("one")
	ctx, _, _ := session.Next()
	now := time.Now()
	voice := &Voice{Ear: &voicetest.Ear{Text: "Stop!", At: now.Add(-300 * time.Millisecond)}, Mouth: &voicetest.Mouth{}, Session: session}
	voice.listen(now)
	if ctx.Err() == nil {
		t.Error("the task goes on")
	}
}

func TestDictation(t *testing.T) {
	session := session.New(nil)
	ear := &voicetest.Ear{}
	voice := &Voice{Ear: ear, Mouth: &voicetest.Mouth{}, Session: session}
	for _, heard := range []string{"start dictation", "Dear Sam,", "how are you?", "stop dictation", "open it"} {
		ear.Hear(heard, time.Now().Add(-2*time.Second))
		voice.listen(time.Now())
	}
	if got := session.Waiting(); !reflect.DeepEqual(got, []string{"type “Dear Sam,”", "type “ how are you?”", "open it"}) {
		t.Errorf("got %q", got)
	}
}

func TestSentences(t *testing.T) {
	text := "I opened version 3.5 of it, e.g. the new one. Done!\n```go\nx := 1. Really?\n```\nShall I go on? " + strings.Repeat("word ", 60)
	want := []string{"I opened version 3.5 of it, e.g. the new one.", "Done!", "Shall I go on?"}
	for _, size := range []int{1, 7, len(text)} {
		var split splitter
		var got []string
		for rest := text; rest != ""; rest = rest[min(size, len(rest)):] {
			got = append(got, split.add(rest[:min(size, len(rest))])...)
		}
		got = append(got, split.rest())
		if len(got) != 5 || !reflect.DeepEqual(got[:3], want) {
			t.Errorf("in pieces of %d: %q", size, got)
		}
	}
}

func TestPatience(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"Open the calendar.": sentencePause, "open the calendar": PauseLength, "open the calendar and": thinkingPause, "Yes.": PauseLength,
	} {
		if got := patience(text, phrase.Words(text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestDictationQueuesWhileTyping(t *testing.T) {
	s := session.New(nil)
	ear := &voicetest.Ear{}
	v := &Voice{Ear: ear, Mouth: &voicetest.Mouth{}, Session: s}
	v.obey("dictate")
	for i, text := range []string{"One", "two", "three"} {
		ear.Hear(text, time.Now().Add(-2*time.Second))
		v.listen(time.Now())
		if i == 0 {
			s.Close()
			if _, task, ok := s.Next(); !ok || task != "type “One”" {
				t.Fatal(task)
			}
		}
	}
	if s.Spoken() || !reflect.DeepEqual(s.Waiting(), []string{"type “ two”", "type “ three”"}) {
		t.Fatalf("interrupted=%v, queued=%q", s.Spoken(), s.Waiting())
	}
	s.Done()
}

type unavailableRecognizer struct{ voicetest.Ear }

func (*unavailableRecognizer) Problem() error {
	return errors.New("lfm3-audio unavailable")
}

func TestRecognitionFailureShowsRecovery(t *testing.T) {
	ear := &unavailableRecognizer{}
	captions := make(chan string, 1)
	v := &Voice{Ear: ear, Mouth: &voicetest.Mouth{}, Session: session.New(nil), Caption: func(text string) { captions <- text }}
	if err := v.SetListening(true); err != nil {
		t.Fatal(err)
	}
	defer v.SetListening(false)
	select {
	case msg := <-captions:
		if msg != ear.Problem().Error() || v.Listening() || ear.On {
			t.Fatalf("caption %q, microphone on %v", msg, ear.On)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no recovery instructions")
	}
}

func TestOnlyAnswersAreShown(t *testing.T) {
	mouth := &voicetest.Mouth{}
	var caption string
	var shown int
	v := Voice{on: true, OnScreenOnly: true, Mouth: mouth, Caption: func(text string) { caption = text; shown++ }}
	v.Begin()
	v.Hear("The row isn't opening. Let me try another way.")
	v.End(false)
	if shown != 0 {
		t.Fatalf("showed a remark about the next step: %q", caption)
	}
	v.Begin()
	v.Hear("Opened ")
	v.Hear("**Calculator**. The answer is 12.")
	v.End(true)
	if caption != "Opened Calculator. The answer is 12." || shown != 1 || len(mouth.All()) > 0 {
		t.Fatalf("caption %q, shown %d times, spoken %q", caption, shown, mouth.All())
	}
	// A long answer appears while it's written, and goes if it was none after all.
	long := strings.Repeat("word ", remarkLength/5+1)
	v.Begin()
	v.Hear(long)
	if caption != long {
		t.Fatalf("a long answer has to wait for its end: %q", caption)
	}
	v.End(false)
	if caption != "" {
		t.Fatalf("a long remark stayed: %q", caption)
	}
	v.Say("Next result.")
	if caption != "Next result." || mouth.Saying() {
		t.Fatalf("caption %q, speaking %v", caption, mouth.Saying())
	}
}

func TestWhatIsHeardIsNotShown(t *testing.T) {
	s := session.New(nil)
	ear := &voicetest.Ear{Text: "Open the calendar.", At: time.Now().Add(-2 * time.Second)}
	v := &Voice{Ear: ear, Mouth: &voicetest.Mouth{}, Session: s, OnScreenOnly: true, Caption: func(text string) { t.Errorf("showed %q", text) }}
	v.listen(time.Now())
	if got := s.Waiting(); !reflect.DeepEqual(got, []string{"Open the calendar."}) {
		t.Errorf("queue %q", got)
	}
}

// TestSetAloud turns speaking on and off while the microphone stays on.
func TestSetAloud(t *testing.T) {
	ear, mouth := &voicetest.Ear{}, &voicetest.Mouth{}
	session := session.New(nil)
	voice := &Voice{Ear: ear, Mouth: mouth, Session: session, OnScreenOnly: true}
	if err := voice.SetListening(true); err != nil {
		t.Fatal(err)
	}
	defer voice.SetListening(false)
	voice.Say("Only shown.")
	if mouth.Saying() {
		t.Error("spoke too early")
	}
	if err := voice.SetAloud(true); err != nil || !voice.Listening() {
		t.Fatalf("stopped listening: %v", err)
	}
	voice.Say("Now aloud.")
	if !mouth.Saying() {
		t.Error("doesn't speak")
	}
	if err := voice.SetAloud(false); err != nil || mouth.Saying() {
		t.Errorf("goes on speaking: %v", err)
	}
	voice.Say("Only shown again.")
	if mouth.Saying() {
		t.Error("still speaks")
	}
	ear.Fails = errors.New("no microphone")
	if err := voice.SetAloud(true); err == nil || voice.Listening() {
		t.Error("a microphone that doesn't come back should be off")
	}
	ear.Fails = nil
}
