//go:build linux || darwin

package main

import (
	"image"
	"time"

	"toolazy/src/internal/gesture"
	"toolazy/src/internal/ink"
)

// handTools are the tools for a hand, in the order that sweeping goes through them.
// An icon is lines around the middle of its place.
var handTools = []struct {
	tool        gesture.Tool
	name, color string
	icon        [][]ink.Point
}{
	{gesture.Pointer, "Selector", "#00C5FF", [][]ink.Point{
		{{X: -5, Y: -9}, {X: -5, Y: 7}, {X: -1, Y: 3}, {X: 2, Y: 9}, {X: 5, Y: 8}, {X: 2, Y: 2}, {X: 7, Y: 2}, {X: -5, Y: -9}}}},
	{gesture.Pen, "Pen", "#FF7030", [][]ink.Point{
		{{X: -8, Y: 8}, {X: -6, Y: 2}, {X: 4, Y: -8}, {X: 8, Y: -4}, {X: -2, Y: 6}, {X: -8, Y: 8}},
		{{X: 1, Y: -5}, {X: 5, Y: -1}}}},
	{gesture.Eraser, "Eraser", "#FF8AC4", [][]ink.Point{
		{{X: -8, Y: 2}, {X: 2, Y: -8}, {X: 8, Y: -2}, {X: -2, Y: 8}, {X: -8, Y: 2}},
		{{X: -3, Y: -3}, {X: 3, Y: 3}},
		{{X: -2, Y: 8}, {X: 9, Y: 8}}}},
}

const (
	paletteStep, paletteHeight = 76.0, 72.0
	// paletteUp leaves room for the Dock.
	paletteUp = 100.0
	// paletteFor is how long it stays after the tool changed.
	paletteFor = 2 * time.Second
)

// palette shows the tools, and which one the hand has.
type palette struct {
	tool    gesture.Tool
	visible bool
	// choosing is the tool that a sign is picking, and quarters how far that is, from
	// 0 to 4.
	choosing gesture.Tool
	quarters int
}

// paletteNow has the palette up while the hand is open to sweep or makes a sign, for a moment after a
// change, and for as long as the hand has a tool that draws or erases.
func paletteNow(tool gesture.Tool, action gesture.Action, sinceChange time.Duration) palette {
	signing := action.Progress > 0
	return palette{tool, action.Open || signing || tool != gesture.Pointer || sinceChange < paletteFor,
		action.Choosing, int(action.Progress * 4)}
}

func paletteArea(screen ink.Rect) ink.Rect {
	width := paletteHeight + paletteStep*float64(len(handTools)-1) + 16
	return ink.Rect{X: screen.X + (screen.W-width)/2, Y: screen.Y + screen.H - paletteUp - paletteHeight, W: width, H: paletteHeight}
}

// draw puts it on a canvas, which may be only a part of the screen.
func (p palette) draw(on *ink.Canvas, screen ink.Rect) {
	area := paletteArea(screen)
	if !p.visible || on.Pixels(area).Empty() {
		return
	}
	line := func(width float64, color string, points ...ink.Point) {
		on.Paint(ink.Op{Points: points, Width: width, Color: color}, ink.Rect{})
	}
	middle, round := area.Mid(), area.H/2
	line(area.H, "#1C1C1E", ink.Point{X: area.X + round, Y: middle.Y}, ink.Point{X: area.X + area.W - round, Y: middle.Y})
	for index, one := range handTools {
		at := ink.Point{X: middle.X + paletteStep*(float64(index)-float64(len(handTools)-1)/2), Y: area.Y + 27}
		icon, name := "#A0A0A6", "#A0A0A6"
		if one.tool == p.tool {
			line(40, one.color, at)
			icon, name = "#1C1C1E", "#FFFFFF"
		} else if one.tool == p.choosing && p.quarters > 0 { // it fills up while the sign is held
			line(10*float64(p.quarters), "#55555A", at)
			icon, name = "#FFFFFF", "#FFFFFF"
		}
		for _, stroke := range one.icon {
			points := make([]ink.Point, len(stroke))
			for i, point := range stroke {
				points[i] = ink.Point{X: at.X + point.X, Y: at.Y + point.Y}
			}
			line(2, icon, points...)
		}
		words := on.Layout(one.name, "", 12, 0)
		on.Print(words, ink.Rect{X: at.X - float64(words.Width)/on.Scale/2, Y: area.Y + 50}, ink.Color(name), image.Rectangle{Max: on.Image.Rect.Max}, false)
		words.Face.Close()
	}
}
