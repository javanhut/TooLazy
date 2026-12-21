// Package ink owns the pixels. Hosts receive only damaged, premultiplied RGBA tiles.
package ink

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"toolazy/src/internal/geometry"
)

type Point = geometry.Point
type Rect = geometry.Rect
type Kind int

const (
	Stroke Kind = iota
	Text
	Erase
	TileSize = 256
)

type Op struct {
	Kind              Kind
	Points            []Point
	Area              Rect
	Text, Font, Color string
	Width, Size       float64
}

// Canvas coordinates are logical units, relative to the output's global origin.
// Only the owner goroutine may update a canvas.
type Canvas struct {
	Area  Rect
	Scale float64
	Image *image.RGBA
	dirty map[image.Point]bool
}

func New(area Rect, scale float64) *Canvas {
	if scale <= 0 {
		scale = 1
	}
	return &Canvas{Area: area, Scale: scale, Image: image.NewRGBA(image.Rect(0, 0, int(math.Ceil(area.W*scale)), int(math.Ceil(area.H*scale)))), dirty: make(map[image.Point]bool)}
}
func (c *Canvas) Pixels(r Rect) image.Rectangle {
	r = r.Intersection(c.Area)
	if r.Empty() {
		return image.Rectangle{}
	}
	x, y := (r.X-c.Area.X)*c.Scale, (r.Y-c.Area.Y)*c.Scale
	return image.Rect(int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x+r.W*c.Scale)), int(math.Ceil(y+r.H*c.Scale))).Intersect(c.Image.Bounds())
}
func (c *Canvas) Logical(r image.Rectangle) Rect {
	if r.Empty() {
		return Rect{}
	}
	return Rect{X: c.Area.X + float64(r.Min.X)/c.Scale, Y: c.Area.Y + float64(r.Min.Y)/c.Scale, W: float64(r.Dx()) / c.Scale, H: float64(r.Dy()) / c.Scale}
}
func (c *Canvas) Damage(r image.Rectangle) {
	r = r.Intersect(c.Image.Bounds())
	if r.Empty() {
		return
	}
	for y := r.Min.Y / TileSize * TileSize; y < r.Max.Y; y += TileSize {
		for x := r.Min.X / TileSize * TileSize; x < r.Max.X; x += TileSize {
			c.dirty[image.Pt(x, y)] = true
		}
	}
}
func (c *Canvas) Flush(send func(image.Rectangle)) {
	for p := range c.dirty {
		send(image.Rectangle{Min: p, Max: p.Add(image.Pt(TileSize, TileSize))}.Intersect(c.Image.Bounds()))
	}
	clear(c.dirty)
}
func Color(hex string) color.RGBA {
	n, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
	if err != nil {
		n = 0x1a42bf
	}
	return color.RGBA{R: byte(n >> 16), G: byte(n >> 8), B: byte(n), A: 255}
}

func (c *Canvas) Paint(op Op, clip Rect) Rect {
	limit := c.Image.Bounds()
	if !clip.Empty() {
		limit = c.Pixels(clip)
	}
	if limit.Empty() {
		return Rect{}
	}
	if op.Kind == Text {
		layout := c.Layout(op.Text, op.Font, op.Size, op.Area.W)
		defer layout.Face.Close()
		return c.Print(layout, op.Area, Color(op.Color), limit, false)
	}
	if len(op.Points) == 0 {
		if op.Kind != Erase {
			return Rect{}
		}
		r := c.Pixels(op.Area).Intersect(limit)
		draw.Draw(c.Image, r, image.Transparent, image.Point{}, draw.Src)
		c.Damage(r)
		return c.Logical(r)
	}
	radius := op.Width * c.Scale / 2
	if radius <= 0 {
		radius = .75 * c.Scale
	}
	var touched image.Rectangle
	ink := Color(op.Color)
	start := op.Points[0]
	for i, end := range op.Points {
		if i == 0 && len(op.Points) > 1 {
			continue
		}
		ax, ay := (start.X-c.Area.X)*c.Scale, (start.Y-c.Area.Y)*c.Scale
		bx, by := (end.X-c.Area.X)*c.Scale, (end.Y-c.Area.Y)*c.Scale
		start = end
		// Short pieces keep the work proportional to length even on diagonals.
		steps := max(1, int(math.Ceil(math.Max(math.Abs(bx-ax), math.Abs(by-ay))/32)))
		dx, dy := bx-ax, by-ay
		length := dx*dx + dy*dy
		pad := radius + .5
		for k := range steps {
			lo, hi := float64(k)/float64(steps), float64(k+1)/float64(steps)
			x0, y0, x1, y1 := ax+lo*dx, ay+lo*dy, ax+hi*dx, ay+hi*dy
			r := image.Rect(int(math.Floor(min(x0, x1)-pad)), int(math.Floor(min(y0, y1)-pad)), int(math.Ceil(max(x0, x1)+pad)), int(math.Ceil(max(y0, y1)+pad))).Intersect(limit)
			if r.Empty() {
				continue
			}
			touched = touched.Union(r)
			c.Damage(r)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					px, py := float64(x)+.5-ax, float64(y)+.5-ay
					t := 0.
					if length > 0 {
						t = min(1, max(0, (px*dx+py*dy)/length))
					}
					if t < lo || (t >= hi && k+1 != steps) {
						continue
					}
					u, v := px-t*dx, py-t*dy
					if u*u+v*v >= pad*pad {
						continue
					}
					a := int(min(1., pad-math.Sqrt(u*u+v*v))*255 + .5)
					p := c.Image.Pix[c.Image.PixOffset(x, y):][:4]
					for j, b := range [4]byte{ink.R, ink.G, ink.B, 255} {
						if op.Kind == Erase {
							b = 0
						}
						p[j] = byte((int(b)*a + int(p[j])*(255-a) + 127) / 255)
					}
				}
			}
		}
	}
	return c.Logical(touched)
}

func parsed(data []byte) func() *opentype.Font {
	return sync.OnceValue(func() *opentype.Font {
		f, err := opentype.Parse(data)
		if err != nil {
			panic(err)
		}
		return f
	})
}

var regular, mono = parsed(goregular.TTF), parsed(gomono.TTF)

type Layout struct {
	Face                        font.Face
	Lines                       []string
	Width, Height, Step, Ascent int
}

func (c *Canvas) Layout(text, name string, size, width float64) Layout {
	f := regular()
	if name == "mono" {
		f = mono()
	}
	if size <= 0 {
		size = 16
	}
	face, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: size * c.Scale, DPI: 72, Hinting: font.HintingFull})
	m := face.Metrics()
	out := Layout{Face: face, Step: m.Height.Ceil(), Ascent: m.Ascent.Ceil()}
	add := func(line string) {
		out.Lines = append(out.Lines, line)
		out.Width = max(out.Width, font.MeasureString(face, line).Ceil())
		out.Height += out.Step
	}
	for _, line := range strings.Split(text, "\n") {
		var row string
		for _, letter := range line {
			if width > 0 && row != "" && font.MeasureString(face, row+string(letter)).Ceil() > int(width*c.Scale) {
				add(row)
				row = ""
			}
			row += string(letter)
		}
		add(row)
	}
	return out
}
func (c *Canvas) Print(l Layout, at Rect, col color.RGBA, limit image.Rectangle, center bool) Rect {
	x, y := int(math.Round((at.X-c.Area.X)*c.Scale)), int(math.Round((at.Y-c.Area.Y)*c.Scale))
	r := image.Rect(x-2, y-2, x+l.Width+2, y+l.Height+2).Intersect(limit)
	if r.Empty() {
		return Rect{}
	}
	pen := font.Drawer{Dst: c.Image.SubImage(r).(*image.RGBA), Src: image.NewUniform(col), Face: l.Face}
	for _, line := range l.Lines {
		left := x
		if center {
			left += (l.Width - font.MeasureString(l.Face, line).Ceil()) / 2
		}
		pen.Dot = fixed.P(left, y+l.Ascent)
		pen.DrawString(line)
		y += l.Step
	}
	c.Damage(r)
	return c.Logical(r)
}
