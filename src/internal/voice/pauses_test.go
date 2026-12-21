//go:build darwin

package voice

import (
	"testing"
	"time"

	"toolazy/src/internal/session"
	"toolazy/src/internal/voice/voicetest"
)

// replay has a person say pieces, with pauses between them, into the microphone of
// a Local, on a clock of its own. Recognition takes 400 ms. It returns what became
// requests, how long after the last sound each was sent, and how long after it the
// person was first shown that they'd been heard.
func replay(t *testing.T, pieces ...any) (requests []string, after []time.Duration, cue time.Duration) {
	t.Helper()
	const recognition = 400 * time.Millisecond
	l := &Local{}
	s := session.New(nil)
	v := &Voice{Ear: l, Mouth: &voicetest.Mouth{}, Session: s, on: true}
	var d detector
	type due struct {
		at   time.Time
		text string
	}
	var queue []due
	now, said, cue := time.Now(), "", time.Duration(-1)
	var lastSound time.Time
	frames := func(duration time.Duration, loud bool) {
		for end := now.Add(duration); now.Before(end); now = now.Add(20 * time.Millisecond) {
			var frame [frameSize]int16
			if loud {
				for i := range frame {
					frame[i] = 900
				}
				lastSound, cue = now, -1
			}
			l.mu.Lock()
			if clip := l.hearFrame(&d, frame[:], now); clip != nil {
				queue = append(queue, due{now.Add(recognition), said})
			}
			for len(queue) > 0 && !now.Before(queue[0].at) {
				l.transcribed(queue[0].text, true)
				queue = queue[1:]
			}
			l.mu.Unlock()
			if cue < 0 && l.Pending() {
				cue = now.Sub(lastSound)
			}
			v.listen(now)
			if got := s.Waiting(); len(got) > len(requests) {
				requests = got
				after = append(after, now.Sub(lastSound))
			}
		}
	}
	for _, piece := range pieces {
		switch piece := piece.(type) {
		case string:
			said = piece
			frames(time.Duration(len(piece))*60*time.Millisecond, true)
		case time.Duration:
			frames(piece, false)
		}
	}
	frames(3*time.Second, false)
	return requests, after, cue
}

// TestRequestWithPauses is a request said with a pause in the middle, which used to
// become two.
func TestRequestWithPauses(t *testing.T) {
	for _, pause := range []time.Duration{350 * time.Millisecond, 500 * time.Millisecond, 700 * time.Millisecond} {
		requests, after, cue := replay(t, "Open Brave", pause, "and search for sloths.")
		t.Logf("pause %v: %q, sent %v after the last sound, cue after %v", pause, requests, after, cue)
		if len(requests) != 1 || requests[0] != "Open Brave and search for sloths." {
			t.Errorf("pause %v: got %q", pause, requests)
		}
		// Recognition takes 400 ms after the 300 ms that end a recording; a whole
		// sentence mustn't wait longer than that.
		if len(after) == 1 && after[0] > 760*time.Millisecond {
			t.Errorf("pause %v: sent %v after the last sound", pause, after[0])
		}
		if cue < 0 || cue > 360*time.Millisecond {
			t.Errorf("pause %v: shown it was heard after %v", pause, cue)
		}
	}
	// A real pause between two requests still parts them.
	if requests, _, _ := replay(t, "Open Brave.", 2*time.Second, "Search for sloths."); len(requests) != 2 {
		t.Errorf("two requests became %q", requests)
	}
	// "and" at the end waits longer for the rest.
	if requests, _, _ := replay(t, "Open Brave and", 1200*time.Millisecond, "search for sloths."); len(requests) != 1 {
		t.Errorf("a request ending in “and” was cut: %q", requests)
	}
}

// TestCommandNotHeldBack makes sure that waiting for whole requests doesn't slow
// down "stop".
func TestCommandNotHeldBack(t *testing.T) {
	l := &Local{}
	s := session.New(nil)
	s.Add("work")
	s.Next()
	v := &Voice{Ear: l, Mouth: &voicetest.Mouth{}, Session: s, on: true}
	now := time.Now()
	l.spoke, l.latest = now, now
	l.heard = []string{"Stop."}
	v.listen(now.Add(700 * time.Millisecond))
	if s.Check() == nil {
		t.Fatal("not stopped")
	}
}
