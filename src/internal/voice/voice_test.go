package voice

import (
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
