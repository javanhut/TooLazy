//go:build darwin

package mac_test

import (
	"testing"

	"toolazy/src/internal/mac"
)

func TestCharactersStayWhole(t *testing.T) {
	// A family emoji is seven code points, and é here is two.
	if got := len(mac.Characters("a👨‍👩‍👧‍👦e\u0301!")); got != 4 {
		t.Errorf("got %d characters", got)
	}
	if got := mac.Characters(""); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestIntersection(t *testing.T) {
	window := mac.Rect{X: 10, Y: 10, W: 100, H: 100}
	if got := window.Intersection(mac.Rect{X: 50, Y: 0, W: 100, H: 30}); got != (mac.Rect{X: 50, Y: 10, W: 60, H: 20}) {
		t.Errorf("overlap: %v", got)
	}
	if got := window.Intersection(mac.Rect{X: 300, Y: 300, W: 5, H: 5}); !got.Empty() {
		t.Errorf("apart: %v", got)
	}
}
