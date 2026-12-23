//go:build linux || darwin

package main

import (
	"image/png"
	"os"
	"testing"
	"time"

	"toolazy/src/internal/gesture"
	"toolazy/src/internal/ink"
)

// TestPaletteShowsTool marks the tool in use, and only that one. With
// TOOLAZY_PALETTE_PNG set to a path, it also saves what that looks like.
func TestPaletteShowsTool(t *testing.T) {
	screen := ink.Rect{X: 1000, W: 400, H: 300}
	for _, tool := range []gesture.Tool{gesture.Pointer, gesture.Pen, gesture.Eraser} {
		canvas := ink.New(screen, 2)
		palette{tool: tool, visible: true}.draw(canvas, screen)
		area := paletteArea(screen)
		for index, one := range handTools {
			// Beside the icon, inside the mark.
			at := canvas.Pixels(ink.Rect{X: area.Mid().X + paletteStep*float64(index-1) - 16, Y: area.Y + 27, W: 1, H: 1}).Min
			if marked := canvas.Image.RGBAAt(at.X, at.Y) == ink.Color(one.color); marked != (one.tool == tool) {
				t.Errorf("with tool %d, %s is marked: %v", tool, one.name, marked)
			}
		}
		if path := os.Getenv("TOOLAZY_PALETTE_PNG"); path != "" && tool == gesture.Eraser {
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, canvas.Image); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestPaletteFillsUp shows a tool being picked, and which one is still in use. With
// TOOLAZY_SIGN_PNG set to a path, it also saves what that looks like.
func TestPaletteFillsUp(t *testing.T) {
	screen := ink.Rect{W: 400, H: 300}
	halfway := paletteNow(gesture.Pointer, gesture.Action{Choosing: gesture.Pen, Progress: 0.8}, time.Minute)
	plain, filling := ink.New(screen, 2), ink.New(screen, 2)
	palette{tool: gesture.Pointer, visible: true}.draw(plain, screen)
	halfway.draw(filling, screen)
	area := paletteArea(screen)
	for index := range handTools {
		at := plain.Pixels(ink.Rect{X: area.Mid().X + paletteStep*float64(index-1) - 12, Y: area.Y + 27, W: 1, H: 1}).Min
		if changed := plain.Image.RGBAAt(at.X, at.Y) != filling.Image.RGBAAt(at.X, at.Y); changed != (index == 1) {
			t.Errorf("%s changed: %v", handTools[index].name, changed)
		}
	}
	if path := os.Getenv("TOOLAZY_SIGN_PNG"); path != "" {
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if err := png.Encode(file, filling.Image); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPaletteComesAndGoes(t *testing.T) {
	for _, test := range []struct {
		tool  gesture.Tool
		open  bool
		since time.Duration
		want  bool
	}{
		{gesture.Pointer, false, time.Minute, false}, // not over the person's work
		{gesture.Pointer, true, time.Minute, true},
		{gesture.Pointer, false, time.Second, true},
		{gesture.Pen, false, time.Minute, true},
		{gesture.Eraser, false, time.Minute, true},
	} {
		if got := paletteNow(test.tool, gesture.Action{Open: test.open}, test.since); got.visible != test.want {
			t.Errorf("%+v: shown %v", test, got.visible)
		}
	}
}
