package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"toolazy/src/internal/desktop"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
)

// handSwitch turns control by hand on and off during `toolazy run`. The camera is
// off until the person asks for it, on the command line or in words. The model has
// no way to.
type handSwitch struct {
	display int // from 1, or 0 for the main one
	control *session.Session
	say     func(string)

	mu      sync.Mutex
	stop    context.CancelFunc
	clear   chan struct{}
	pointed mac.Point
	when    time.Time
}

// pointedFor is how long after pointing it still counts: saying what to do, and
// understanding it, takes a while.
const pointedFor = 4 * time.Second

// attach has the engine know what the person points at, and clear their drawing
// along with its own.
func (s *handSwitch) attach(engine *desktop.Desktop) {
	engine.Pointed = func() (mac.Point, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.pointed, s.stop != nil && time.Since(s.when) < pointedFor
	}
	engine.Cleared = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		select {
		case s.clear <- struct{}{}:
		default: // off, or already asked
		}
	}
}

// asked handles what the person says about the camera, and reports whether it was
// about that. It answers from elsewhere, as whoever asks may be holding a lock.
func (s *handSwitch) asked(task string) bool {
	switch strings.Join(phrase.Words(task), " ") {
	case "turn on the camera", "turn the camera on", "camera on", "turn on hand gestures", "turn on gestures", "start hand gestures":
		if s.on() {
			go s.say("Turning on the camera.")
		} else {
			go s.say("The camera is already on.")
		}
		return true
	case "turn off the camera", "turn the camera off", "camera off", "turn off hand gestures", "turn off gestures", "stop hand gestures":
		s.off()
		go s.say("The camera is off.")
		return true
	}
	return false
}

// on starts it, and reports whether it was off.
func (s *handSwitch) on() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		return false
	}
	ctx, stop := context.WithCancel(context.Background())
	s.stop, s.clear, s.when = stop, make(chan struct{}, 1), time.Time{}
	clear := s.clear
	go func() {
		err := s.run(ctx, clear)
		s.mu.Lock()
		cancelled := ctx.Err() != nil // before stop, which cancels it too
		if !cancelled {               // it ended by itself
			stop()
			s.stop = nil
		}
		s.mu.Unlock()
		if err != nil && !cancelled || errors.Is(err, errNoCamera) {
			notice.Logf("No control by hand: %v.", err)
			s.say(err.Error() + ".")
		}
		if errors.Is(err, errNoCamera) {
			mac.OpenPrivacySettings("Camera")
		}
	}()
	return true
}

func (s *handSwitch) off() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

func (s *handSwitch) run(ctx context.Context, clear chan struct{}) error {
	displays := mac.Displays()
	number := max(s.display, 1)
	if number > len(displays) {
		return errors.New("that display isn't connected")
	}
	display := displays[number-1]
	h := hands{
		area: display.Bounds, scale: display.Scale, clear: clear, target: target, say: s.say,
		pointer: func(ink.Rect) (func(ink.Point, bool) error, func(), error) { return point, func() {}, nil },
		// TooLazy and the person don't share the pointer. And a question from TooLazy
		// needs a real click or key, not something that looked like a pinch.
		busy: func() bool {
			doing, _, _ := s.control.Now()
			return doing == session.Acting || doing == session.Asking
		},
		aimed: func(at ink.Point) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.pointed, s.when = at, time.Now()
		},
	}
	h.control.Margin = handMargin
	return h.run(ctx)
}

// point moves the system pointer, and clicks there.
func point(at ink.Point, click bool) error {
	mac.MoveMouse(at)
	if click {
		mac.MouseDown(at, false, 1)
		mac.MouseUp(at, false, 1)
	}
	return nil
}

func openPointer(_ context.Context, _ ink.Rect) (func(ink.Point, bool) error, func(), error) {
	if !mac.CanUseAccessibility() {
		mac.RequestAccessibility()
		return nil, nil, errors.New("allow Accessibility and retry, or use --preview")
	}
	mac.SetTimeout(.08)
	return point, func() {}, nil
}
func target(p ink.Point) ink.Rect {
	if !mac.CanUseAccessibility() {
		return ink.Rect{}
	}
	e := mac.HitTest(p)
	if e == 0 {
		return ink.Rect{}
	}
	defer e.Release()
	r, ok := e.Frame()
	if ok && r.Contains(p) && r.W < 600 && r.H < 350 {
		return r
	}
	return ink.Rect{}
}
