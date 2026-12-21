//go:build darwin

package voice

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
)

func TestDetector(t *testing.T) {
	var d detector
	feed := func(count int, value int16) int {
		var frame [frameSize]int16
		for i := range frame {
			frame[i] = value
		}
		clips := 0
		for range count {
			if _, clip := d.push(frame[:]); clip != nil {
				clips++
			}
		}
		return clips
	}
	if feed(100, 10)+feed(2, 800)+feed(30, 0) != 0 {
		t.Fatal("transcribed silence or click")
	}
	if feed(12, 800)+feed(10, 0)+feed(12, 900) != 0 || feed(50, 0) != 1 {
		t.Fatal("lost or split speech")
	}
}

func TestLocalHushCancelsSpeech(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	l := &Local{cancel: cancel, queue: []sentence{{1, "hello"}}}
	l.Hush()
	if ctx.Err() == nil || l.Saying() {
		t.Fatal("still speaking")
	}
}

// Exercise both real local models without microphone or speaker access.
func TestOllamaDictation(t *testing.T) {
	if os.Getenv("TOOLAZY_TEST_OLLAMA") != "1" {
		t.Skip("requires local phonon and lfm3-audio")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	l := &Local{}
	v := Voice{Ear: l, Mouth: l, Session: session.New(nil)}
	for _, s := range []string{"Start dictation.", "The sloth is typing."} {
		pcm, err := phonon(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		pcm = append(pcm, make([]int16, frameSize*30)...)
		var d detector
		for len(pcm) >= frameSize {
			_, clip := d.push(pcm[:frameSize])
			pcm = pcm[frameSize:]
			if clip == nil {
				continue
			}
			text, err := transcribe(ctx, clip)
			if err != nil {
				t.Fatal(err)
			}
			l.heard = append(l.heard, text)
			v.listen(time.Now())
		}
	}
	got := v.Session.Waiting()
	if len(got) != 1 || !strings.HasPrefix(got[0], phrase.TypeOrder) || strings.Join(phrase.Words(got[0]), " ") != "type the sloth is typing" {
		t.Fatalf("got %q", got)
	}
}

func TestDelayedEcho(t *testing.T) {
	now := time.Now()
	var p playbackHistory
	spans := []span{{text: "Open Calculator.", number: 1, start: 0, end: 12000}, {text: "Stop listening.", number: 2, start: 12000, end: 24000}}
	var clip recording
	clip.track(p.at(now, 300, spans))
	clip.track(p.at(now.Add(500*time.Millisecond), 13000, spans))
	var tail recording
	tail.track(p.at(now.Add(700*time.Millisecond), 24000, nil))
	var later recording
	later.track(p.at(now.Add(3*time.Second), 24000, nil))
	if clip.accept("Open calculator", false) || clip.accept("Stop listening", false) || tail.accept("Stop listening.", false) {
		t.Fatal("speaker echo became a command")
	}
	if !clip.accept("Pause", true) || !clip.accept("Switch to Notes", false) || !later.accept("Stop listening.", false) {
		t.Fatal("discarded a real command")
	}
	if clip.accept("An unrelated sound.", true) {
		t.Fatal("accepted overlapping speech without echo cancellation")
	}
}
