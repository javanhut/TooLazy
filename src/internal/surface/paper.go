package surface

import (
	"image"
	"toolazy/src/internal/ink"
)

// Paper keeps the nib out of the retained pixels, including during erasure.
type Paper struct {
	*ink.Canvas
	Window *Window
	Err    error
	nib    ink.Rect
	color  string
}

func (p *Paper) present() {
	if p.Window == nil || p.Err != nil {
		return
	}
	p.Err = p.Window.Present(p.Canvas, func(tile *image.RGBA) {
		if p.nib.Empty() || p.Pixels(p.nib).Intersect(tile.Bounds()).Empty() {
			return
		}
		at := p.nib.Mid()
		pen := ink.New(p.Logical(tile.Bounds()), p.Scale)
		pen.Image.Pix = tile.Pix
		for _, v := range []struct {
			width float64
			color string
		}{{10, "#FFFFFF"}, {7, p.color}} {
			pen.Paint(ink.Op{Points: []ink.Point{at}, Width: v.width, Color: v.color}, ink.Rect{})
		}
	})
}
func (p *Paper) DrawInk(op ink.Op, clip ink.Rect) ink.Rect {
	r := p.Paint(op, clip)
	p.present()
	return r
}
func (p *Paper) ClearInk(area ink.Rect) {
	if area.Empty() {
		area = p.Area
	}
	p.DrawInk(ink.Op{Kind: ink.Erase, Area: area}, ink.Rect{})
}
func (p *Paper) ShowNib(visible bool, at ink.Point, color string) {
	p.Damage(p.Pixels(p.nib))
	p.nib = ink.Rect{}
	if visible {
		p.nib = ink.Rect{X: at.X - 6, Y: at.Y - 6, W: 12, H: 12}
		p.color = color
		p.Damage(p.Pixels(p.nib))
	}
	p.present()
}
