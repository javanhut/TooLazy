package desktop

import (
	"slices"
	"sync"
	"time"

	"toolazy/src/internal/mac"
)

// pinned is a mark, and the element it belongs to if there is one.
type pinned struct {
	mark    mac.Mark
	subject tracked
	// frame is where the subject was when the mark was last drawn.
	frame mac.Rect
	// missed counts looks in a row that didn't find the subject. A busy app can
	// fail to answer once.
	missed int
}

// marker keeps marks on what they point at: they move with it, hide while its
// app isn't in front, and go when it goes.
type marker struct {
	host host

	mu     sync.Mutex
	pins   []pinned
	shown  []mac.Mark
	until  time.Time
	follow bool // whether a goroutine is following
}

// put replaces all marks. They go away at until.
func (m *marker) put(pins []pinned, until time.Time) {
	m.update(pins, until, false)
}

func (m *marker) update(pins []pinned, until time.Time, add bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if add && time.Now().Before(m.until) {
		pins = append(m.pins, pins...)
		if m.until.After(until) {
			until = m.until
		}
	} else {
		m.release()
	}
	m.pins, m.until = pins, until
	m.step(time.Now())
	if len(m.pins) > 0 && !m.follow {
		m.follow = true
		go m.run()
	}
}

func (m *marker) release() {
	for _, pin := range m.pins {
		if pin.subject != nil {
			pin.subject.Release()
		}
	}
	m.pins = nil
}

func (m *marker) run() {
	for {
		pause(100)
		m.mu.Lock()
		m.step(time.Now())
		if len(m.pins) == 0 {
			m.follow = false
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()
	}
}

// step brings the drawing up to date. The caller holds the lock.
func (m *marker) step(now time.Time) {
	if !now.Before(m.until) {
		m.release()
	}
	front, _ := m.host.FrontApp()
	var marks []mac.Mark
	kept := m.pins[:0]
	for _, pin := range m.pins {
		if pin.subject == nil {
			marks, kept = append(marks, pin.mark), append(kept, pin)
			continue
		}
		frame, ok := pin.subject.Frame()
		if !ok || frame.Empty() {
			if pin.missed++; pin.missed >= 3 {
				pin.subject.Release()
				continue
			}
			frame = pin.frame
		} else {
			pin.missed = 0
		}
		pin.mark.Area.X += frame.X - pin.frame.X
		pin.mark.Area.Y += frame.Y - pin.frame.Y
		if pin.mark.Kind == mac.Circle || pin.mark.Kind == mac.Box {
			pin.mark.Area.W, pin.mark.Area.H = frame.W, frame.H
		}
		pin.frame = frame
		kept = append(kept, pin)
		if pin.subject.PID() == front.PID && pin.missed == 0 {
			marks = append(marks, pin.mark)
		}
	}
	m.pins = kept
	if !slices.Equal(marks, m.shown) {
		m.shown = marks
		m.host.Show(marks)
	}
}
