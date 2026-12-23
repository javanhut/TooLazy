package gesture

import (
	"testing"
	"time"
)

// hand makes a hand with some fingers straight, 30 pixels a second of nothing
// else. In a picture of 100 by 100, the index finger points at 30,20.
func hand(index, others bool) Hand {
	spots := [joints]Spot{0: {X: 50, Y: 100}, 4: {X: 10, Y: 60}, 5: {X: 30, Y: 60}, 6: {X: 30, Y: 45}, 8: {X: 30, Y: 70}, 9: {X: 50, Y: 60}, 17: {X: 70, Y: 60}}
	if index {
		spots[8].Y = 20
	}
	for _, tip := range []Joint{12, 16, 20} {
		spots[tip-2], spots[tip] = Spot{X: 50, Y: 45}, Spot{X: 50, Y: 70}
		if others {
			spots[tip].Y = 20
		}
	}
	return Hand{Joints: spots, Shape: spots, Sure: 1}
}

func pinching() Hand {
	pinch := hand(true, false)
	pinch.Joints[4], pinch.Shape[4] = pinch.Joints[8], pinch.Shape[8]
	return pinch
}

// moved shifts a hand in the picture, but not its shape.
func moved(h Hand, x, y float64) Hand {
	for i := range h.Joints {
		h.Joints[i].X += x
		h.Joints[i].Y += y
	}
	return h
}

// film feeds a controller 30 pictures a second.
type film struct {
	Controller
	now time.Time
}

func (f *film) show(h Hand, pictures int) (all []Action) {
	if f.now.IsZero() {
		f.now = time.Unix(1, 0)
	}
	for range pictures {
		f.now = f.now.Add(time.Second / 30)
		all = append(all, f.Update(h, 100, 100, f.now))
	}
	return all
}

func (f *film) hide(pictures int) (all []Action) {
	for range pictures {
		f.now = f.now.Add(time.Second / 30)
		all = append(all, f.Missing(f.now))
	}
	return all
}

func clicks(actions []Action) (count int) {
	for _, action := range actions {
		if action.Click {
			count++
		}
	}
	return count
}

func TestAimAndClick(t *testing.T) {
	var f film
	if got := f.show(pinching(), 20); clicks(got) != 0 || got[19].Visible {
		t.Error("a pinch without aiming first did something")
	}
	aim := f.show(hand(true, false), 10)
	if last := aim[9]; !last.Visible || last.Aim != (Point{.7, .2}) { // mirrored
		t.Fatalf("aimed at %+v", last)
	}
	if got := f.show(pinching(), 30); clicks(got) != 1 || got[0].Click {
		t.Errorf("%d clicks for one long pinch, or at once", clicks(got))
	}
	f.show(hand(true, false), 10)
	if got := f.show(pinching(), 10); clicks(got) != 1 {
		t.Errorf("%d clicks for the second pinch", clicks(got))
	}
}

// TestPinchThroughGaps clicks though the finger bends before it reaches the thumb,
// and the hand is lost for a moment, where it aimed before that.
func TestPinchThroughGaps(t *testing.T) {
	var f film
	f.show(hand(true, false), 15)
	bending := moved(hand(true, false), 0, 12) // the tip drops on the way
	f.show(bending, 2)
	f.show(hand(false, false), 3)
	f.hide(2)
	got := f.show(moved(pinching(), 0, 12), 10)
	if clicks(got) != 1 {
		t.Fatalf("%d clicks", clicks(got))
	}
	for _, action := range got {
		if action.Click && (action.Aim.X != .7 || action.Aim.Y > .24) {
			t.Errorf("clicked at %+v, not where it aimed", action.Aim)
		}
	}
	f = film{}
	f.show(hand(true, false), 15)
	f.hide(15)
	if got := f.show(pinching(), 10); clicks(got) != 0 {
		t.Error("clicked long after aiming")
	}
}

func TestOpenPalmStops(t *testing.T) {
	var f film
	f.show(hand(true, false), 10)
	if got := f.show(hand(true, true), 2); got[1].Visible {
		t.Error("an open palm aims")
	}
	if got := f.show(pinching(), 10); clicks(got) != 0 {
		t.Error("clicked right after an open palm")
	}
}

func TestSweepAndDraw(t *testing.T) {
	var f film
	sweep := func(x, y float64) (all []Action) {
		for step := range 8 {
			all = append(all, f.show(moved(hand(true, true), x*float64(step)/7, y*float64(step)/7), 1)...)
		}
		f.show(hand(false, false), 30)
		return all
	}
	undone := func(actions []Action) (count int) {
		for _, action := range actions {
			if action.Undo {
				count++
			}
		}
		return count
	}
	if undone(sweep(0, 40)) != 0 {
		t.Error("undid something with the pointer")
	}
	sweep(-40, 0) // to the person's right
	if f.Tool != Pen {
		t.Fatal("no pen after a sweep to the right")
	}
	f.show(hand(true, false), 10)
	var strokes []Action
	for step := range 12 {
		for _, action := range f.show(moved(pinching(), float64(step), 0), 1) {
			if action.Ink {
				strokes = append(strokes, action)
			}
			if action.Click {
				t.Error("the pen clicked")
			}
		}
	}
	if len(strokes) < 8 || strokes[0].Continue || !strokes[1].Continue || strokes[len(strokes)-1].Aim.X >= strokes[0].Aim.X {
		t.Errorf("drew %+v", strokes)
	}
	if undone(sweep(0, 40)) != 1 {
		t.Error("a sweep down doesn't undo once")
	}
	for _, step := range []struct {
		x    float64
		want Tool
	}{{-40, Eraser}, {-40, Eraser}, {40, Pen}, {40, Pointer}, {40, Pointer}} {
		if got := sweep(step.x, 0); f.Tool != step.want || !got[0].Open {
			t.Errorf("a sweep of %v got tool %d, want %d", step.x, f.Tool, step.want)
		}
	}
}

// TestErase rubs for as long as the fingers touch, and never clicks.
func TestErase(t *testing.T) {
	f := film{Controller: Controller{Tool: Eraser}}
	f.show(hand(true, false), 10)
	got := f.show(pinching(), 10)
	if last := got[9]; !last.Ink || !last.Continue || clicks(got) != 0 {
		t.Errorf("got %+v and %d clicks", last, clicks(got))
	}
}

// TestPointAtCamera knows a finger that points at the camera, and so looks short.
func TestPointAtCamera(t *testing.T) {
	short := hand(true, false)
	short.Joints[8].Y = 50
	var f film
	if got := f.show(short, 10); !got[9].Visible {
		t.Error("not seen as pointing")
	}
}

// raised is a hand with the index finger and the next few held up.
func raised(fingers int) Hand {
	h := hand(true, false)
	for _, tip := range []Joint{12, 16, 20}[:fingers-1] {
		h.Joints[tip].Y, h.Shape[tip].Y = 20, 20
	}
	return h
}

func TestSignsPickTools(t *testing.T) {
	var f film
	for _, step := range []struct {
		fingers int
		want    Tool
	}{{2, Pen}, {3, Eraser}, {2, Pen}, {2, Pointer}, {3, Eraser}, {3, Pointer}} {
		before := f.Tool
		if f.show(raised(step.fingers), 5); f.Tool != before {
			t.Error("picked at once, without holding the sign")
		}
		got := f.show(raised(step.fingers), 60) // held for long, it still counts once
		if f.Tool != step.want {
			t.Errorf("%d fingers got tool %d, want %d", step.fingers, f.Tool, step.want)
		}
		if got[0].Choosing != step.want || got[0].Progress <= 0 || got[59].Progress != 0 || clicks(got) != 0 || got[59].Visible {
			t.Errorf("%d fingers: %+v, then %+v", step.fingers, got[0], got[59])
		}
		f.show(hand(true, false), 15)
	}
}

func TestSignSurvivesMissedPictures(t *testing.T) {
	var f film
	for range 6 {
		f.show(raised(2), 4)
		f.hide(1)
	}
	if f.Tool != Pen {
		t.Error("missed pictures kept it from counting")
	}
	for range 6 { // flickers, but it's the same sign all along
		f.show(raised(2), 8)
		f.show(hand(true, false), 2)
		f.hide(3)
	}
	if f.Tool != Pen {
		t.Error("counted one sign twice")
	}
}

func TestOpeningAndClosingIsNoSign(t *testing.T) {
	var f film
	for range 5 {
		f.show(hand(true, false), 10)
		f.show(raised(2), 3)
		f.show(raised(3), 3)
		f.show(hand(true, true), 10)
		f.show(raised(3), 3)
		f.show(raised(2), 3)
	}
	odd := hand(true, false) // index and little finger
	odd.Joints[20].Y, odd.Shape[20].Y = 20, 20
	f.show(odd, 60)
	if f.Tool != Pointer {
		t.Errorf("got tool %d", f.Tool)
	}
}

// TestSignThenDraw needs an aim before the next pinch does anything.
func TestSignThenDraw(t *testing.T) {
	var f film
	f.show(raised(2), 15)
	for _, action := range f.show(pinching(), 10) {
		if action.Ink {
			t.Fatal("drew without aiming")
		}
	}
	f.show(hand(true, false), 10)
	if got := f.show(pinching(), 10); !got[9].Ink {
		t.Error("the pen doesn't draw")
	}
}
