package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"toolazy/src/internal/desktop"
	"toolazy/src/internal/gesture"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
)

// handSwitch turns control by hand on and off during `toolazy run`. The camera is
// off until the person asks for it, on the command line, in words or in the menu bar.
// The model can only turn it off.
type handSwitch struct {
	display int // from 1, or 0 for the main one
	control *session.Session
	say     func(string)
	// changed hears whether it's on, whenever that changes. It may be nil.
	changed func(on bool)
	// work is control by hand itself, until the context ends. Nil for the real one.
	work func(ctx context.Context, clear chan struct{}) error

	mu     sync.Mutex
	stop   context.CancelFunc
	clear  chan struct{}
	pick   chan gesture.Tool
	places gesture.Places
}

// attach has the engine know what the person points at, and clear their drawing
// along with its own.
func (s *handSwitch) attach(engine *desktop.Desktop) {
	engine.Pointed = func() (all []desktop.Indicated) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.stop == nil {
			return nil
		}
		for _, place := range s.places.Recent(time.Now()) {
			all = append(all, desktop.Indicated(place))
		}
		return all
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
	if tool, ok := toolNamed(task); ok {
		return s.use(tool)
	}
	return false
}

// toolNamed is the tool someone asks for by name, and by nothing else: "the pen", or
// "switch to the eraser, please".
func toolNamed(task string) (gesture.Tool, bool) {
	name := strings.TrimSuffix(strings.Join(phrase.Words(task), " "), " please")
	for _, order := range []string{"use ", "switch to ", "give me ", "the "} {
		name = strings.TrimPrefix(name, order)
	}
	switch strings.TrimSuffix(name, " tool") {
	case "pen":
		return gesture.Pen, true
	case "eraser", "rubber":
		return gesture.Eraser, true
	case "selector", "pointer":
		return gesture.Pointer, true
	}
	return gesture.Pointer, false
}

// use has the hand go on with a tool, and reports whether the camera is on for that.
// The icons on the screen show it, so there's nothing to say.
func (s *handSwitch) use(tool gesture.Tool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil {
		return false
	}
	select {
	case <-s.pick: // only the latest counts
	default:
	}
	select {
	case s.pick <- tool:
	default: // it's still starting
	}
	return true
}

// on starts it, and reports whether it was off.
func (s *handSwitch) on() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		return false
	}
	ctx, stop := context.WithCancel(context.Background())
	s.stop, s.clear, s.pick, s.places = stop, make(chan struct{}, 1), make(chan gesture.Tool, 1), gesture.Places{}
	s.tell(true)
	clear, work := s.clear, s.work
	if work == nil {
		work = s.run
	}
	go func() {
		err := work(ctx, clear)
		s.mu.Lock()
		cancelled := ctx.Err() != nil // before stop, which cancels it too
		if !cancelled {               // it ended by itself
			stop()
			s.stop = nil
			s.tell(false)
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

func (s *handSwitch) isOn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stop != nil
}

// off stops it, and reports whether it was on.
func (s *handSwitch) off() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil {
		return false
	}
	s.stop()
	s.stop = nil
	s.tell(false)
	return true
}

// tell passes on a change. The caller holds the lock, so changes arrive in order.
func (s *handSwitch) tell(on bool) {
	if s.changed != nil {
		s.changed(on)
	}
}

// turn is for the menu.
func (s *handSwitch) turn(on bool) {
	if on {
		s.on()
	} else {
		s.off()
	}
}

// offForModel is the camera_off tool.
func (s *handSwitch) offForModel() tool.Result {
	if s.off() {
		return tool.Result{Text: "The camera is off. Everything else is still running."}
	}
	return tool.Result{Text: "The camera was already off."}
}

func (s *handSwitch) run(ctx context.Context, clear chan struct{}) error {
	displays := mac.Displays()
	number := max(s.display, 1)
	if number > len(displays) {
		return errors.New("that display isn't connected")
	}
	display := displays[number-1]
	s.mu.Lock()
	pick := s.pick
	s.mu.Unlock()
	h := hands{
		area: display.Bounds, scale: display.Scale, clear: clear, pick: pick, target: target, say: s.say,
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
			s.places.Add(at, time.Now())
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
