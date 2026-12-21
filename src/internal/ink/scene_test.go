package ink_test

import (
	"image"
	"testing"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/surface"
)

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
		return apply(map[string]any{"items": []any{map[string]any{"kind": "line", "name": name, "width": 6.0, "color": color, "points": []any{[]any{x, y}, []any{a, b}}}}})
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
