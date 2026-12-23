//go:build darwin

package desktop

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

// TestPointing tells the model which control a finger in the air means, also after
// the hand is down again, but not in the next task.
func TestPointing(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{})
	button := fake.elements[0]
	at, pointing := button.Frame.Mid(), true
	d.Pointed = func() []Indicated {
		if !pointing {
			return nil
		}
		return []Indicated{{At: at, Seen: time.Now()}}
	}
	if !strings.Contains(d.Situation(), "The user is pointing at something") {
		t.Errorf("situation: %s", d.Situation())
	}
	pointing = false
	look := func() string {
		t.Helper()
		result, err := d.See(false, 0)
		if err != nil {
			t.Fatal(err)
		}
		return result.Text
	}
	if text := look(); !strings.Contains(text, "The user is pointing at") || !strings.Contains(text, "which is [1]") {
		t.Errorf("after lowering the hand: %s", text)
	}
	if strings.Contains(d.Situation(), "pointing") || strings.Contains(look(), "pointing at") {
		t.Error("still pointing in the next task")
	}

	pointing = true
	at = mac.Point{X: button.Frame.X - 10, Y: button.Frame.Y - 10} // a near miss
	if text := look(); !strings.Contains(text, "which is [1]") {
		t.Errorf("just beside it: %s", text)
	}
	at = mac.Point{X: -5000, Y: 0} // on another display
	if text := look(); strings.Contains(text, "pointing at") {
		t.Errorf("elsewhere: %s", text)
	}
}

// TestClearDrawings wipes the model's drawing and what was drawn by hand.
func TestClearDrawings(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{})
	cleared := 0
	d.Cleared = func() { cleared++ }
	draw := map[string]any{"animate": false, "items": []any{map[string]any{"kind": "line", "points": []any{[]any{json.Number("10"), json.Number("10")}, []any{json.Number("90"), json.Number("90")}}}}}
	if result := CallTool(d, "ink", draw); result.IsError {
		t.Fatal(result.Text)
	}
	if _, done, err := d.Quick("clear the drawings"); !done || err != nil {
		t.Fatal(done, err)
	}
	if last := fake.ink[len(fake.ink)-1]; !last.clear || !last.clip.Empty() || cleared == 0 {
		t.Errorf("left something: %+v, asked %d times", last, cleared)
	}
	before := len(fake.ink)
	if result := CallTool(d, "ink", draw); result.IsError || len(fake.ink) != before+1 {
		t.Errorf("can't draw on after that: %s", result.Text)
	}
}

// pointAt has the person point at places now, for the task that comes.
func pointAt(d *Desktop, places ...Indicated) {
	seen := time.Now()
	for index := range places {
		places[index].Seen = seen
	}
	d.Pointed = func() []Indicated { return append([]Indicated{}, places...) }
}

func observed(t *testing.T, d *Desktop, whole bool) (string, *image.Config) {
	t.Helper()
	result, err := d.See(whole, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.JPEG == nil {
		return result.Text, nil
	}
	size, err := jpeg.DecodeConfig(bytes.NewReader(result.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	return result.Text, &size
}

func TestPutThisThere(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{Images: true})
	first, second := fake.elements[0], fake.elements[4]
	pointAt(d, Indicated{At: first.Frame.Mid()}, Indicated{At: second.Frame.Mid()})
	if now := d.Situation(); !strings.Contains(now, "2 places") {
		t.Error(now)
	}
	text, picture := observed(t, d, false)
	if !strings.Contains(text, `(1) 130,110, which is [1] "Open"; (2) 530,110, which is [5] "Zoom"`) {
		t.Error(text)
	}
	if picture != nil {
		t.Error("a picture of something with a name slows the model down for nothing")
	}
	// Still pointing at the last one doesn't make it forget the first.
	pointAt(d, Indicated{At: second.Frame.Mid()})
	if text, _ := observed(t, d, false); !strings.Contains(text, "(1) 130,110") {
		t.Error("forgot the first:", text)
	}
}

func TestLoopAroundThings(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{Images: true})
	area := mac.Rect{X: 90, Y: 90, W: 190, H: 50}
	pointAt(d, Indicated{At: area.Mid(), Area: area})
	d.Situation()
	before := bytes.Clone(d.last.frame.Pix)
	text, picture := observed(t, d, false)
	if !strings.Contains(text, `loop around the area from 90,90 to 280,140, with [1] "Open", [2] "Send"`) || strings.Contains(text, "[4]\n") {
		t.Error(text)
	}
	if picture == nil || !strings.Contains(text, "close-up") || picture.Width > d.screen.Width || picture.Height > d.screen.Width {
		t.Errorf("close-up: %+v", picture)
	}
	if _, picture := observed(t, d, false); picture != nil {
		t.Error("sent the same close-up twice")
	}
	text, picture = observed(t, d, true)
	if picture == nil || picture.Width != d.screen.Width || strings.Contains(text, "close-up") {
		t.Errorf("the whole screen was asked for: %+v", picture)
	}
	if !bytes.Equal(before, d.last.frame.Pix) {
		t.Error("the marks are in the picture that positions are checked against")
	}
}

func TestCloseUpsStayInThePicture(t *testing.T) {
	d := bench(t, newFake(), Options{Images: true})
	for _, places := range [][]Indicated{
		{{At: mac.Point{X: 1, Y: 1}}},
		{{At: mac.Point{X: 999, Y: 799}}},
		{{At: mac.Point{X: 500, Y: 400}, Area: mac.Rect{W: 1000, H: 800}}},
		{{At: mac.Point{X: 5, Y: 700}}, {At: mac.Point{X: 700, Y: 600}}, {At: mac.Point{X: 700, Y: 60}}, {At: mac.Point{X: 990, Y: 400}}},
	} {
		d.pointed = places
		got := d.closeUps()
		if got == nil || got.Rect.Dx() > d.screen.Width || got.Rect.Dy() > d.screen.Width || got.Rect.Dx() < 50 {
			t.Errorf("%v: %v", places, got.Bounds())
		}
	}
	d.last.frame = nil
	if d.closeUps() != nil {
		t.Error("a picture from nothing")
	}
}

func TestClickThisWithoutAModel(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{})
	at := func(index int) Indicated { return Indicated{At: fake.elements[index].Frame.Mid()} }
	pointAt(d, at(0))
	if _, did, done, err := quick(d, fake, "Click this, please."); !done || err != nil || !strings.Contains(did, "click {130 110}") {
		t.Error(did, done, err)
	}
	time.Sleep(2 * time.Millisecond)
	if now := d.Situation(); strings.Contains(now, "pointing") {
		t.Error("the next task starts with it:", now)
	}
	// It's no way around approvals.
	pointAt(d, at(1))
	if _, did, done, err := quick(d, fake, "click this"); !done || err == nil || did != "" || len(fake.asked) != 1 {
		t.Error("Send:", did, done, err)
	}
	between := mac.Point{X: 180, Y: 110} // 20 from Open and 20 from Send
	loop := Indicated{At: at(0).At, Area: fake.elements[0].Frame}
	for name, place := range map[string][]Indicated{"nothing": nil, "between two": {{At: between}}, "empty space": {{At: mac.Point{X: 700, Y: 600}}}, "a loop": {loop}} {
		pointAt(d, place...)
		if _, did, done, err := quick(d, fake, "click this"); done || err != nil || did != "" {
			t.Errorf("%s: did %s, %v, %v", name, did, done, err)
		}
	}
}
