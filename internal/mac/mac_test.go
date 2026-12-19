package mac

import (
	"image"
	"os"
	"testing"
	"time"
)

// What has to run on the main thread is done here, because tests run elsewhere
// and nothing is serving the main thread while they do.
var picture, offset *image.RGBA

func TestMain(m *testing.M) {
	marks := []Mark{{Circle, Rect{100, 100, 80, 40}, "Press here"}, {Arrow, Rect{X: 380, Y: 280}, ""}}
	picture = RenderOverlay(marks, true, 400, 300)
	offset = RenderOverlay(nil, false, 400, 300)
	os.Exit(m.Run())
}

func TestOverlayDrawsWhereTold(t *testing.T) {
	if picture == nil || offset == nil {
		t.Fatal("nothing was drawn")
	}
	orange := func(x, y int) bool {
		at := picture.RGBAAt(x, y)
		return at.A > 200 && at.R > 200 && at.B < 120
	}
	// The ring is 10 points outside the element, whose middle stays clear.
	for _, point := range []image.Point{{140, 90}, {140, 150}, {90, 120}, {190, 120}} {
		if !orange(point.X, point.Y) {
			t.Errorf("no ring at %v: %v", point, picture.RGBAAt(point.X, point.Y))
		}
	}
	if picture.RGBAAt(140, 120).A != 0 {
		t.Error("the ring covers the element")
	}
	// Near the corner, the arrow's tail flips to stay on the screen.
	if !orange(345, 245) {
		t.Error("no arrow pointing at the corner")
	}
	for _, value := range offset.Pix {
		if value != 0 {
			t.Fatal("drew something though there is nothing to show")
		}
	}
}

func TestDisplays(t *testing.T) {
	displays := Displays()
	if len(displays) == 0 {
		t.Skip("no display is on")
	}
	for index, display := range displays {
		if display.Main != (index == 0) || display.Bounds.Empty() || display.Scale < 1 {
			t.Errorf("display %d: %+v", index+1, display)
		}
	}
	if main := displays[0].Bounds; main.X != 0 || main.Y != 0 {
		t.Errorf("the main display is at %v", main)
	}
}

func TestStoppingWithoutAWatchIsHarmless(t *testing.T) {
	StopUser()
	if UserStopped() || Watching() {
		t.Error("claims to be watching")
	}
	if UserIdle() < time.Minute {
		t.Error("claims to have seen the person")
	}
}
