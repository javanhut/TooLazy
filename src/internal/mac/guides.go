//go:build darwin

package mac

import (
	"image"
	"image/draw"
	"log"
	"slices"
	"sync"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/surface"
)

type guideLayer struct {
	sync.Mutex
	area   Rect
	marks  []Mark
	active bool
	window *surface.Window
	canvas *ink.Canvas
	dirty  []image.Rectangle
}

var guides guideLayer

func badge(r Rect) Mark {
	return Mark{Kind: Text, Area: Rect{X: r.Mid().X - 140, Y: r.Y + r.H - 48}, Label: "AI in control · press Esc twice to stop"}
}
func RenderOverlay(marks []Mark, active bool, w, h int) *image.RGBA {
	c := ink.New(Rect{W: float64(w), H: float64(h)}, 1)
	for _, m := range marks {
		c.Guide(m)
	}
	if active {
		c.Guide(badge(c.Area))
	}
	return c.Image
}
func PlaceOverlay(area Rect) {
	guides.Lock()
	defer guides.Unlock()
	if guides.area == area {
		return
	}
	guides.window.Close()
	guides.area = area
	guides.window = nil
	guides.canvas = nil
	guides.dirty = nil
	guides.update()
}
func SetActive(active bool) {
	guides.Lock()
	defer guides.Unlock()
	if guides.active != active {
		guides.active = active
		guides.update()
	}
}
func Show(marks []Mark) {
	guides.Lock()
	defer guides.Unlock()
	guides.marks = slices.Clone(marks)
	guides.update()
}
func (g *guideLayer) update() {
	if g.area.Empty() || g.window == nil && len(g.marks) == 0 && !g.active {
		return
	}
	if g.window == nil {
		scale := displayFor(g.area).Scale
		w, err := surface.Open(g.area, scale, 0)
		if err != nil {
			log.Print(err)
			return
		}
		g.window = w
		g.canvas = ink.New(g.area, scale)
	}
	c := g.canvas
	for _, r := range g.dirty {
		draw.Draw(c.Image, r, image.Transparent, image.Point{}, draw.Src)
	}
	for _, m := range g.marks {
		c.Guide(m)
	}
	if g.active {
		c.Guide(badge(g.area))
	}
	old := g.dirty
	g.dirty = nil
	c.Flush(func(r image.Rectangle) { g.dirty = append(g.dirty, r) })
	for _, list := range [][]image.Rectangle{old, g.dirty} {
		for _, r := range list {
			c.Damage(r)
		}
	}
	if err := g.window.Present(c, nil); err != nil {
		log.Print(err)
		g.window.Close()
		g.window = nil
	}
}
