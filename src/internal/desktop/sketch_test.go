//go:build darwin

package desktop

import (
	"math"
	"strings"
	"testing"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/wire"
)

func TestFreeSpot(t *testing.T) {
	screen := mac.Rect{W: 1000, H: 800}
	work := mac.Rect{X: 300, Y: 200, W: 300, H: 300} // such as an artboard
	area, side := freeSpot(work, 200, 200, screen, nil)
	if side != "to the right of" || area != (mac.Rect{X: 624, Y: 200, W: 200, H: 200}) {
		t.Errorf("with room everywhere: %s %+v", side, area)
	}
	// A panel on the right: the left is free.
	panel := mac.Rect{X: 700, Y: 0, W: 300, H: 800}
	if area, side := freeSpot(work, 200, 200, screen, []mac.Rect{panel}); side != "to the left of" || !area.Intersection(panel).Empty() {
		t.Errorf("beside a panel: %s %+v", side, area)
	}
	// Against the right edge, it stays on the screen, and off the work.
	edge := mac.Rect{X: 800, Y: 100, W: 190, H: 300}
	area, _ = freeSpot(edge, 300, 300, screen, nil)
	if !area.Intersection(edge).Empty() || area.X < 0 || area.X+area.W > 1000 || area.Y+area.H > 800 {
		t.Errorf("at the edge: %+v", area)
	}
	// Bigger than any room left: as little cover as can be, never the work.
	wide := mac.Rect{X: 100, Y: 100, W: 800, H: 600}
	area, _ = freeSpot(wide, 400, 400, screen, nil)
	if shared := area.Intersection(wide); !shared.Empty() && shared.W*shared.H >= 400*400 {
		t.Errorf("covered all of it: %+v", area)
	}
}

// sketcher draws with the show tool on a simulated Mac.
func sketcher(t *testing.T) (*Desktop, *fakeMac, func(string) (string, bool)) {
	t.Helper()
	fake := newFake()
	desktop := bench(t, fake, Options{})
	t.Cleanup(func() { desktop.Show(nil, 0) })
	return desktop, fake, func(raw string) (string, bool) {
		t.Helper()
		arguments, err := wire.Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		result := CallTool(desktop, "show", arguments.(map[string]any))
		return result.Text, !result.IsError
	}
}

func shown(d *Desktop) []mac.Mark {
	d.marks.mu.Lock()
	defer d.marks.mu.Unlock()
	return append([]mac.Mark(nil), d.marks.shown...)
}

// TestDiagram draws named boxes with words inside, joined by arrows that follow
// them, and changes one part at a time.
func TestDiagram(t *testing.T) {
	d, _, show := sketcher(t)
	text, ok := show(`{"seconds":600,"shapes":[
		{"shape":"box","name":"api","at":[100,300],"to":[300,400],"words":"API"},
		{"shape":"box","name":"db","at":[600,300],"to":[800,400],"words":"Database"},
		{"shape":"arrow","link":["api","db"],"words":"SQL","name":"query"}]}`)
	if !ok || !strings.Contains(text, `"api", "db", "query"`) {
		t.Fatal(text)
	}
	got := shown(d)
	if len(got) != 4 || !got[0].Style.Inside || got[0].Label != "API" {
		t.Fatalf("drew %+v", got)
	}
	arrow, label := got[2], got[3]
	start, end := mac.Point{X: arrow.Area.X, Y: arrow.Area.Y}, mac.Point{X: arrow.Area.X + arrow.Area.W, Y: arrow.Area.Y + arrow.Area.H}
	// From the right edge of one box to the left edge of the other, not their middles.
	if arrow.Kind != mac.Connector || math.Abs(start.X-300) > 8 || math.Abs(end.X-600) > 8 || start.Y != 350 || end.Y != 350 {
		t.Errorf("arrow from %+v to %+v", start, end)
	}
	if label.Kind != mac.Text || label.Label != "SQL" || label.Area.X < 400 || label.Area.X > 450 {
		t.Errorf("its words %+v", label)
	}

	// Move one box: the arrow follows, the other box stays.
	if text, ok := show(`{"move":[{"name":"db","by":[0,200]}]}`); !ok {
		t.Fatal(text)
	}
	got = shown(d)
	if got[1].Area.Y != 510 || got[0].Area.Y != 310 || got[2].Area.H <= 100 {
		t.Errorf("after moving: %+v", got)
	}
	// Change one box: it keeps its place in the drawing.
	if text, ok := show(`{"append":true,"shapes":[{"shape":"box","name":"api","at":[100,300],"to":[300,400],"words":"Gateway","fill":"#1C2A4A"}]}`); !ok {
		t.Fatal(text)
	}
	got = shown(d)
	if len(got) != 4 || got[0].Label != "Gateway" || got[0].Style.Fill != "#1C2A4A" {
		t.Errorf("after changing it: %+v", got)
	}
	// What can't be done changes nothing.
	for _, bad := range []string{
		`{"remove":["cache"]}`, `{"move":[{"name":"cache","by":[1,1]}]}`,
		`{"append":true,"shapes":[{"shape":"arrow","link":["api","cache"]}]}`,
		`{"append":true,"shapes":[{"shape":"circle","link":["api","db"]}]}`,
		`{"remove":"api"}`, `{"move":[{"name":"api"}]}`,
	} {
		if text, ok := show(bad); ok {
			t.Errorf("%s: %s", bad, text)
		}
	}
	if after := shown(d); len(after) != 4 {
		t.Errorf("a failed change changed it: %+v", after)
	}
	// Removing a box takes what joins it along.
	if text, ok := show(`{"remove":["db"]}`); !ok || !strings.Contains(text, `Parts by name: "api".`) {
		t.Fatal(text)
	}
	if got := shown(d); len(got) != 1 || got[0].Label != "Gateway" {
		t.Errorf("after removing: %+v", got)
	}
}

// TestSketchBeside puts a sketch in free space next to the person's work, in its
// own coordinates, and draws in it again by name.
func TestSketchBeside(t *testing.T) {
	d, fake, show := sketcher(t)
	// The work is the button at 400,100, 60x20. Its neighbour to the right is at 500.
	text, ok := show(`{"seconds":600,"place":{"beside":4,"size":[200,150],"name":"idea"},"shapes":[
		{"shape":"text","name":"title","at":[0,0],"words":"Swiss railway direction"},
		{"shape":"circle","name":"face","at":[100,80],"size":100}]}`)
	if !ok || !strings.Contains(text, "Sketched") || !strings.Contains(text, `place {"name":"idea"}`) {
		t.Fatal(text)
	}
	area := d.sketches["idea"]
	work := fake.elements[3].Frame
	if area.Empty() || !area.Intersection(work).Empty() {
		t.Fatalf("sketch at %+v covers %+v", area, work)
	}
	for _, element := range fake.elements {
		if !area.Intersection(element.Frame).Empty() {
			t.Errorf("covers [%d] %+v", element.ID, element.Frame)
		}
	}
	got := shown(d)
	mid := got[1].Area.Mid()
	if got[0].Area.X != area.X || got[0].Area.Y != area.Y || math.Abs(mid.X-area.X-100) > 1e-6 || math.Abs(mid.Y-area.Y-80) > 1e-6 {
		t.Errorf("not in its own coordinates: %+v in %+v", got, area)
	}
	// Notes added later, in the same coordinates.
	if text, ok := show(`{"append":true,"place":{"name":"idea"},"shapes":[{"shape":"text","name":"notes","at":[0,170],"words":"Bold bars, not numerals"}]}`); !ok {
		t.Fatal(text)
	}
	if got := shown(d); len(got) != 3 || got[2].Area.Y != area.Y+170 {
		t.Errorf("added %+v", got)
	}
	if text, ok := show(`{"place":{"name":"nowhere"},"shapes":[{"shape":"text","at":[0,0],"words":"x"}]}`); ok {
		t.Error(text)
	}
	// An invalid replacement changes nothing, the name included.
	for _, bad := range []string{
		`{"place":{"name":"idea"},"shapes":[{"shape":"blob","at":[0,0]}]}`,
		`{"place":{"beside":1,"name":"idea"},"shapes":[{"shape":"blob","at":[0,0]}]}`,
		`{"place":{"beside":1,"name":"new"},"shapes":[{"shape":"blob","at":[0,0]}]}`,
	} {
		if text, ok := show(bad); ok || d.sketches["idea"] != area || len(d.sketches) != 1 || len(shown(d)) != 3 {
			t.Errorf("%s: %s, sketches %+v", bad, text, d.sketches)
		}
	}
	// A valid one can go in the same place, by its name alone.
	if text, ok := show(`{"place":{"name":"idea"},"shapes":[{"shape":"text","at":[0,0],"words":"x"}]}`); !ok || d.sketches["idea"] != area || len(shown(d)) != 1 {
		t.Errorf("replacing it by name: %s", text)
	}
	if text, ok := show(`{"shapes":[]}`); !ok || len(d.sketches) != 0 {
		t.Errorf("after clearing: %s %+v", text, d.sketches)
	}
}

// TestMockupOver draws a proposed look on top of what's there now.
func TestMockupOver(t *testing.T) {
	d, _, show := sketcher(t)
	text, ok := show(`{"place":{"over":[[100,100],[500,400]]},"shapes":[
		{"shape":"box","name":"header","at":[0,0],"to":[400,60],"fill":"#FFFFFF","color":"#111111","words":"New header"},
		{"shape":"box","name":"button","at":[300,250],"to":[390,290],"fill":"#0A84FF","words":"Save"}]}`)
	if !ok || !strings.Contains(text, "Sketched over") {
		t.Fatal(text)
	}
	got := shown(d)
	if got[0].Area != (mac.Rect{X: 110, Y: 110, W: 380, H: 40}) || !got[0].Style.Inside || got[1].Area.X != 410 {
		t.Errorf("mockup %+v", got)
	}
	// Boxes around something on the screen keep their words outside it.
	if _, ok := show(`{"shapes":[{"shape":"box","id":1,"words":"This one"}]}`); !ok || shown(d)[0].Style.Inside {
		t.Errorf("words cover what's pointed out: %+v", shown(d))
	}
}
