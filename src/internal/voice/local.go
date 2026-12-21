package voice

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
	"unicode/utf8"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/permission"
	"toolazy/src/internal/phrase"
)

// Local shares one echo-cancelling device between the two Ollama models.
// Only device access and state changes hold mu, never model requests.
type Local struct {
	ListenOnly bool
	mu         sync.Mutex
	active     bool
	recording  context.CancelFunc
	level      float64
	problem    error
	heard      []string

	number   int
	queue    []sentence
	cancel   context.CancelFunc
	spans    []span
	playback playbackHistory
}

type span struct {
	text          string
	number, chars int
	start, end    int64
}

// SetListenOnly says whether the device is only for listening. It counts from the
// next Open.
func (l *Local) SetListenOnly(only bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ListenOnly = only
}

func (l *Local) Open() (bool, error) {
	if !permission.SetUp(permission.Mac{}, permission.ToListen, 2*time.Minute, func(s string) { notice.Logf("%s", s) }) {
		return false, fmt.Errorf("voice needs Microphone access")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reset()
	echoes, err := mac.StartAudio(true, !l.ListenOnly)
	if err != nil {
		return false, err
	}
	l.active = true
	ctx, cancel := context.WithCancel(context.Background())
	l.recording = cancel
	go l.capture(ctx, echoes)
	return echoes, nil
}

func (l *Local) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reset()
}

func (l *Local) reset() {
	if l.recording != nil {
		l.recording()
		l.recording = nil
	}
	l.hush()
	if l.active {
		mac.StopAudio()
		l.active = false
	}
	l.problem, l.heard, l.level = nil, nil, 0
	l.playback = playbackHistory{}
}

func (l *Local) Level() float64 { l.mu.Lock(); defer l.mu.Unlock(); return l.level }
func (l *Local) Problem() error { l.mu.Lock(); defer l.mu.Unlock(); return l.problem }
func (l *Local) Heard() (string, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.heard) == 0 {
		return "", time.Time{}
	}
	// These are final transcripts, already segmented by silence.
	return l.heard[0], time.Time{}
}
func (l *Local) Next() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.heard) > 0 {
		l.heard = l.heard[1:]
	}
}

const frameSize = mac.AudioRate / 50

// Keep 200 ms before speech to preserve soft initial consonants. Ignore
// isolated clicks and limit a continuous utterance to 20 seconds.
type detector struct {
	samples       []int16
	voiced, quiet int
	noise         float64
}

func (d *detector) push(frame []int16) (float64, []int16) {
	var power float64
	for _, s := range frame {
		power += float64(s) * float64(s)
	}
	rms := math.Sqrt(power / float64(len(frame)))
	level := min(1, math.Max(0, (20*math.Log10((rms+1)/32768)+55)/45))
	d.samples = append(d.samples, frame...)
	if rms > max(180, 3*d.noise) {
		d.voiced++
		d.quiet = 0
	} else {
		d.quiet++
		if d.voiced == 0 {
			d.noise = .95*d.noise + .05*rms
		}
	}
	if d.voiced == 0 && len(d.samples) > 10*frameSize {
		d.samples = d.samples[len(d.samples)-10*frameSize:]
	}
	if d.voiced > 0 && (d.quiet >= 15 || len(d.samples) >= 20*mac.AudioRate) {
		var clip []int16
		if d.voiced >= 5 {
			clip = d.samples
		}
		d.samples, d.voiced, d.quiet = nil, 0, 0
		return level, clip
	}
	return level, nil
}

// Recognition finishes after the last sound, sometimes seconds later. Keep
// the playback reference with the recording instead of checking the speaker
// when the HTTP response arrives.
type playbackHistory struct {
	last  sentence
	until time.Time
}

func (p *playbackHistory) at(now time.Time, played int64, spans []span) sentence {
	for i := len(spans) - 1; i >= 0; i-- {
		s := spans[i]
		if played < s.start {
			continue
		}
		if played < s.end {
			p.last = sentence{s.number, s.text}
			p.until = now.Add(350 * time.Millisecond)
		}
		break
	}
	if now.Before(p.until) {
		return p.last
	}
	return sentence{}
}

type recording struct {
	pcm        []int16
	playback   []string
	lastNumber int
}

func (r *recording) track(s sentence) {
	if s.number == 0 || s.number == r.lastNumber {
		return
	}
	r.lastNumber = s.number
	r.playback = append(r.playback, phrase.Words(s.text)...)
}

func (r recording) accept(text string, echoes bool) bool {
	words := phrase.Words(text)
	if len(words) == 0 {
		return false
	}
	if len(r.playback) == 0 {
		return true
	}
	// Even a spoken command may have come from our own screen readback.
	if isEcho(words, r.playback) {
		return false
	}
	return !echoes || spokenCommand(words) != ""
}

func (l *Local) capture(ctx context.Context, echoes bool) {
	var d detector
	var current recording
	var buf [frameSize]int16
	n := 0
	// Drain microphone frames during model calls so their playback timestamps
	// stay aligned. One recognizer preserves utterance order.
	clips := make(chan recording, 8)
	defer close(clips)
	go l.recognize(ctx, clips, echoes)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for {
			l.mu.Lock()
			if ctx.Err() != nil || l.problem != nil {
				l.mu.Unlock()
				return
			}
			n += mac.Record(buf[n:])
			if n < len(buf) {
				l.mu.Unlock()
				break
			}
			n = 0
			level, clip := d.push(buf[:])
			l.level = level
			if d.voiced > 0 && d.quiet == 0 {
				played, _ := mac.Playback()
				current.track(l.playback.at(time.Now(), played, l.spans))
			}
			l.mu.Unlock()
			if d.voiced != 0 {
				continue
			}
			if clip != nil {
				current.pcm = clip
				select {
				case clips <- current:
				case <-ctx.Done():
					return
				default:
					l.mu.Lock()
					if ctx.Err() == nil {
						l.problem = fmt.Errorf("transcription fell behind, click the microphone to restart")
					}
					l.mu.Unlock()
					return
				}
			}
			current = recording{}
		}
	}
}

func (l *Local) recognize(ctx context.Context, clips <-chan recording, echoes bool) {
	for clip := range clips {
		if ctx.Err() != nil {
			return
		}
		text, err := transcribe(ctx, clip.pcm)
		l.mu.Lock()
		if ctx.Err() != nil || l.problem != nil {
			l.mu.Unlock()
			return
		}
		if err != nil {
			l.problem = fmt.Errorf("lfm3-audio: %w", err)
			l.mu.Unlock()
			return
		}
		if clip.accept(text, echoes) {
			l.heard = append(l.heard, text)
		}
		l.mu.Unlock()
	}
}

func (l *Local) Say(text string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.number++
	l.queue = append(l.queue, sentence{l.number, text})
	if l.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		l.cancel = cancel
		go l.render(ctx)
	}
	return l.number
}

func (l *Local) render(ctx context.Context) {
	for {
		l.mu.Lock()
		if ctx.Err() != nil {
			l.mu.Unlock()
			return
		}
		if len(l.queue) == 0 {
			l.cancel()
			l.cancel = nil
			l.mu.Unlock()
			return
		}
		s := l.queue[0]
		l.mu.Unlock()
		pcm, err := phonon(ctx, s.text)
		l.mu.Lock()
		if ctx.Err() != nil {
			l.mu.Unlock()
			return
		}
		l.queue = l.queue[1:]
		if err == nil && !l.active {
			_, err = mac.StartAudio(false, true)
			l.active = err == nil
		}
		if err == nil {
			played, start := mac.Playback()
			for len(l.spans) > 0 && l.spans[0].end <= played {
				l.spans = l.spans[1:]
			}
			mac.Play(pcm)
			l.spans = append(l.spans, span{s.text, s.number, utf8.RuneCountInString(s.text), start, start + int64(len(pcm))})
		} else {
			notice.Logf("Couldn't play Phonon speech: %v", err)
		}
		l.mu.Unlock()
	}
}

func (l *Local) Hush() { l.mu.Lock(); defer l.mu.Unlock(); l.hush() }
func (l *Local) hush() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	l.queue, l.spans = nil, nil
	if l.active {
		mac.Flush()
	}
}

func (l *Local) Saying() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	played, queued := mac.Playback()
	return len(l.queue) > 0 || played < queued
}

func (l *Local) Position() (int, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	played, _ := mac.Playback()
	for len(l.spans) > 1 && played >= l.spans[0].end {
		l.spans = l.spans[1:]
	}
	if len(l.spans) == 0 {
		return 0, 0
	}
	s := l.spans[0]
	return s.number, int(min(played-s.start, s.end-s.start)) * s.chars / int(s.end-s.start)
}
