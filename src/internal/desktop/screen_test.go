//go:build darwin

package desktop

import (
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

// MARK: Screen and elements

func TestSettling(t *testing.T) {
	start := time.Now()
	after := func(seconds float64) time.Time { return start.Add(time.Duration(seconds * float64(time.Second))) }
	for _, test := range []struct {
		now, changed float64
		want         bool
	}{
		{0.05, -5, false}, {0.16, -5, true}, {0.5, 0.45, false}, {0.6, 0.45, true}, {1.5, 1.49, true},
	} {
		if got := afterBatch.done(after(test.now), start, after(test.changed)); got != test.want {
			t.Errorf("%+v: got %v", test, got)
		}
	}
}

func TestCoordinatesRoundTrip(t *testing.T) {
	screen, grid := mac.Rect{W: 1512, H: 982}, mac.Rect{W: 1000, H: 1000}
	onScreen, onGrid := mac.Point{X: 756, Y: 491}, mac.Point{X: 500, Y: 500}
	if got := convert(onGrid, grid, screen); got != onScreen {
		t.Errorf("to screen: %v", got)
	}
	if got := convert(onScreen, screen, grid); got != onGrid {
		t.Errorf("to grid: %v", got)
	}
	if got := newScreen(mac.Display{Bounds: screen}); got.Width != 1280 || got.Height != 831 {
		t.Errorf("image is %dx%d", got.Width, got.Height)
	}
}

// TestCaptureKeepsTheObservation lets a phone look without making the model's next step stale.
func TestCaptureKeepsTheObservation(t *testing.T) {
	for _, blind := range []bool{true, false} {
		fake := newFake()
		fake.blind = blind
		desktop := bench(t, fake, Options{})
		seen := desktop.last.number
		if err := desktop.Capture(); err != nil {
			t.Fatal(err)
		}
		if (desktop.Glimpse() == nil) != blind {
			t.Errorf("blind %v: wrong about having a picture", blind)
		}
		if desktop.last.number != seen || len(desktop.last.elements) == 0 {
			t.Errorf("blind %v: the model's screen changed", blind)
		}
	}
}
