package ink_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"testing"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/surface"
)

// pair is a position as it comes from JSON.
func pair(x, y float64) []any {
	return []any{json.Number(fmt.Sprint(x)), json.Number(fmt.Sprint(y))}
}

func TestEraseAndRepair(t *testing.T) {
	r := ink.Rect{W: 1024, H: 768}
	paper := &surface.Paper{Canvas: ink.New(r, 1)}
	scene := ink.Scene{Bounds: r, Space: r, Host: paper}
	apply := func(args map[string]any) int {
		t.Helper()
		args["animate"] = false
		if _, err := scene.Apply(args); err != nil {
			t.Fatal(err)
		}
		count := 0
		paper.Flush(func(image.Rectangle) { count++ })
		return count
	}
	line := func(name, color string, x, y, a, b float64) int {
		return apply(map[string]any{"items": []any{map[string]any{"kind": "line", "name": name, "width": json.Number("6"), "color": color, "points": []any{pair(x, y), pair(a, b)}}}})
	}
	line("base", "#FF0000", 10, 80, 950, 80)
	if line("top", "#00FF00", 50, 40, 50, 120) != 1 || paper.Image.RGBAAt(50, 80).G != 255 {
		t.Fatal("local stroke")
	}
	if apply(map[string]any{"remove": []any{"top"}}) != 1 || paper.Image.RGBAAt(50, 80).R != 255 {
		t.Fatal("local repair")
	}
	paper.DrawInk(ink.Op{Kind: ink.Erase, Area: ink.Rect{X: 40, Y: 70, W: 20, H: 20}}, ink.Rect{})
	if paper.Image.RGBAAt(50, 80).A != 0 || paper.Image.RGBAAt(900, 80).A != 255 {
		t.Fatal("partial erasure")
	}
	apply(map[string]any{"clear": true})
	if paper.Image.RGBAAt(900, 80).A != 0 {
		t.Fatal("clear")
	}
}

// TestByHand draws strokes a point at a time, and takes back only the last.
func TestByHand(t *testing.T) {
	r := ink.Rect{W: 1024, H: 768}
	paper := &surface.Paper{Canvas: ink.New(r, 1)}
	scene := ink.Scene{Bounds: r, Space: r, Host: paper}
	scene.Undo() // nothing yet
	for x := 10.0; x <= 900; x += 10 {
		scene.Stroke(ink.Point{X: x, Y: 100}, 4, "#FF0000", x == 10)
	}
	paper.Flush(func(image.Rectangle) {})
	scene.Stroke(ink.Point{X: 500, Y: 50}, 4, "#00FF00", true)
	scene.Stroke(ink.Point{X: 500, Y: 150}, 4, "#00FF00", false)
	tiles := 0
	paper.Flush(func(image.Rectangle) { tiles++ })
	if tiles > 2 || paper.Image.RGBAAt(500, 100).G != 255 || paper.Image.RGBAAt(505, 100).R != 255 {
		t.Fatalf("second stroke: %d tiles", tiles)
	}
	scene.Undo()
	if paper.Image.RGBAAt(500, 100).R != 255 || paper.Image.RGBAAt(500, 60).A != 0 || paper.Image.RGBAAt(900, 100).R != 255 {
		t.Error("undoing the second stroke left the first damaged, or itself")
	}
	scene.Clear()
	if paper.Image.RGBAAt(900, 100).A != 0 {
		t.Error("not cleared")
	}
}

// TestRubByHand erases a piece of a stroke, and not the rest or what's beside it.
func TestRubByHand(t *testing.T) {
	r := ink.Rect{W: 1024, H: 768}
	paper := &surface.Paper{Canvas: ink.New(r, 1)}
	scene := ink.Scene{Bounds: r, Space: r, Host: paper}
	there := func(x, y int) bool { return paper.Image.RGBAAt(x, y).A == 255 }
	for _, y := range []float64{100, 200} {
		scene.Stroke(ink.Point{X: 10, Y: y}, 4, "#FF0000", true)
		scene.Stroke(ink.Point{X: 900, Y: y}, 4, "#FF0000", false)
	}
	scene.Rub(ink.Point{X: 500, Y: 80}, 20, true)
	scene.Rub(ink.Point{X: 500, Y: 120}, 20, false)
	if there(500, 100) || !there(480, 100) || !there(520, 100) || !there(500, 200) {
		t.Fatal("erased the wrong part")
	}
	scene.Stroke(ink.Point{X: 500, Y: 90}, 4, "#00FF00", true)
	scene.Stroke(ink.Point{X: 500, Y: 110}, 4, "#00FF00", false)
	if !there(500, 100) {
		t.Error("can't draw where it was erased")
	}
	scene.Undo()
	if there(500, 100) || !there(480, 100) {
		t.Error("undoing the new stroke brought back what was erased, or took more")
	}
	scene.Undo()
	if !there(500, 100) {
		t.Error("undoing the eraser didn't bring the piece back")
	}
}

// TestStopWithoutAnimation stops a drawing that isn't animated part of the way.
func TestStopWithoutAnimation(t *testing.T) {
	r := ink.Rect{W: 1024, H: 768}
	stopped, checks := errors.New("stopped"), 0
	scene := ink.Scene{Bounds: r, Space: r, Host: &surface.Paper{Canvas: ink.New(r, 1)}, Check: func() error {
		if checks++; checks > 3 {
			return stopped
		}
		return nil
	}}
	var items []any
	for y := 10.0; y <= 200; y += 10 {
		items = append(items, map[string]any{"kind": "line", "points": []any{pair(10, y), pair(900, y)}})
	}
	if _, err := scene.Apply(map[string]any{"animate": false, "items": items}); !errors.Is(err, stopped) || checks != 4 {
		t.Errorf("after %d checks: %v", checks, err)
	}
}
