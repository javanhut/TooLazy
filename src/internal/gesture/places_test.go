package gesture

import (
	"math"
	"math/rand"
	"testing"
	"time"

	"toolazy/src/internal/geometry"
)

// finger moves over a screen, 30 pictures a second, trembling a little.
type finger struct {
	Places
	now    time.Time
	at     geometry.Point
	tremor *rand.Rand
}

func newFinger() *finger {
	return &finger{now: time.Unix(1, 0), tremor: rand.New(rand.NewSource(1))}
}

func (f *finger) step(x, y float64) {
	f.now = f.now.Add(time.Second / 30)
	f.at = geometry.Point{X: x, Y: y}
	f.Add(geometry.Point{X: x + 5*f.tremor.Float64(), Y: y + 5*f.tremor.Float64()}, f.now)
}

func (f *finger) to(x, y, seconds float64) {
	from, steps := f.at, max(1, int(seconds*30))
	for i := 1; i <= steps; i++ {
		part := float64(i) / float64(steps)
		f.step(from.X+part*(x-from.X), from.Y+part*(y-from.Y))
	}
}

func (f *finger) stay(seconds float64) { f.to(f.at.X, f.at.Y, seconds) }

func (f *finger) lower(seconds float64) {
	f.now = f.now.Add(time.Duration(seconds * float64(time.Second)))
}

// around draws an ellipse, which is part of the way around for less than 1.
func (f *finger) around(x, y, w, h, seconds, part float64) {
	steps := int(seconds * 30)
	for i := range steps + 1 {
		angle := 2 * math.Pi * part * float64(i) / float64(steps)
		f.step(x+w/2*math.Cos(angle), y+h/2*math.Sin(angle))
	}
}

func near(p geometry.Point, x, y float64) bool { return math.Hypot(p.X-x, p.Y-y) < 25 }

func TestPlacesInOrder(t *testing.T) {
	f := newFinger()
	f.at = geometry.Point{X: 200, Y: 200}
	f.stay(0.8)
	f.to(900, 500, 0.6)
	f.stay(0.8)
	f.lower(1.5)
	got := f.Recent(f.now)
	if len(got) != 2 || !near(got[0].At, 200, 200) || !near(got[1].At, 900, 500) {
		t.Fatalf("got %+v", got)
	}
	f.lower(3)
	if got := f.Recent(f.now); got != nil {
		t.Errorf("still pointing long after: %+v", got)
	}
}

func TestPassingByIsNoPlace(t *testing.T) {
	f := newFinger()
	f.at = geometry.Point{X: 100, Y: 100}
	f.to(1100, 700, 1.5)
	if got := f.Recent(f.now); len(got) != 1 || !near(got[0].At, 1100, 700) {
		t.Errorf("got %+v, want only where it is now", got)
	}
}

func TestOldPlacesAreForgotten(t *testing.T) {
	f := newFinger()
	f.at = geometry.Point{X: 200, Y: 200}
	f.stay(1)
	for _, x := range []float64{400, 600, 800, 1000, 1200} { // used as a mouse for a while
		f.to(x, 300, 0.5)
		f.stay(1.5)
	}
	got := f.Recent(f.now)
	if len(got) > maxPlaces || !near(got[len(got)-1].At, 1200, 300) || near(got[0].At, 200, 200) {
		t.Errorf("got %+v", got)
	}
}

func TestLoops(t *testing.T) {
	for name, draw := range map[string]func(*finger){
		"round": func(f *finger) { f.around(600, 400, 300, 200, 1.2, 1) },
		"slow":  func(f *finger) { f.around(600, 400, 300, 200, 2.5, 1) },
		"after rest": func(f *finger) {
			f.at = geometry.Point{X: 750, Y: 400}
			f.stay(0.8)
			f.around(600, 400, 300, 200, 1.2, 1)
		},
		"then rest": func(f *finger) {
			f.around(600, 400, 300, 200, 1.2, 1)
			f.stay(1)
		},
		"twice around": func(f *finger) { f.around(600, 400, 300, 200, 2, 2) },
		"rectangle": func(f *finger) {
			f.at = geometry.Point{X: 450, Y: 300}
			f.to(750, 300, .4)
			f.to(750, 500, .3)
			f.to(450, 500, .4)
			f.to(450, 300, .3)
		},
	} {
		f := newFinger()
		draw(f)
		got := f.Recent(f.now)
		if len(got) != 1 || got[0].Area.Empty() || !near(got[0].Area.Mid(), 600, 400) && name != "twice around" ||
			math.Abs(got[0].Area.W-300) > 60 || math.Abs(got[0].Area.H-200) > 60 {
			t.Errorf("%s: got %+v", name, got)
		}
	}
	for name, draw := range map[string]func(*finger){
		"half": func(f *finger) { f.around(600, 400, 300, 200, 1, .5) },
		"tiny": func(f *finger) { f.around(600, 400, 30, 30, 1, 1) },
		"there and back": func(f *finger) {
			f.at = geometry.Point{X: 300, Y: 300}
			f.to(900, 420, .6)
			f.to(300, 300, .6)
		},
		"three things in turn": func(f *finger) {
			f.at = geometry.Point{X: 300, Y: 600}
			f.stay(.5)
			f.to(600, 200, .3)
			f.stay(.5)
			f.to(900, 600, .3)
			f.stay(.5)
			f.to(300, 600, .3)
			f.stay(.5)
		},
	} {
		f := newFinger()
		draw(f)
		for _, one := range f.Recent(f.now) {
			if !one.Area.Empty() {
				t.Errorf("%s: took it for a loop around %+v", name, one.Area)
			}
		}
	}
}

// TestPutThisInThere is a loop, and then a place.
func TestPutThisInThere(t *testing.T) {
	f := newFinger()
	f.around(400, 300, 300, 200, 1.2, 1)
	f.to(1000, 600, .5)
	f.stay(.8)
	if got := f.Recent(f.now); len(got) != 2 || got[0].Area.Empty() || !got[1].Area.Empty() || !near(got[1].At, 1000, 600) {
		t.Errorf("got %+v", got)
	}
}
