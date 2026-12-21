//go:build darwin

package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	"toolazy/src/internal/mac"
)

// TestPointing tells the model which control a finger in the air means, also after
// the hand is down again, but not in the next task.
func TestPointing(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{})
	button := fake.elements[0]
	at, pointing := button.Frame.Mid(), true
	d.Pointed = func() (mac.Point, bool) { return at, pointing }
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
