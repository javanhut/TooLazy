package ink

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

// MarkKind is a shape that can be drawn on the screen.
type MarkKind int

const (
	Circle MarkKind = iota
	Arrow
	Caption
	Box
	Line
	Connector
)

// Style holds optional drawing overrides. Zero values preserve the guide style.
type Style struct {
	Color, Fill, Background, Font string
	FontSize, StrokeWidth         float64
	// Inside centers a box's label inside it, as in a diagram or a mockup, instead
	// of below it.
	Inside bool
}

// Mark is one shape. Only circles and boxes use the size of their area. A line
// goes from its corner to the opposite one, so its size can be negative.
type Mark struct {
	Kind  MarkKind
	Area  Rect
	Label string
	Style Style
}

// Guide is a temporary overlay independent of persistent ink.
func (c *Canvas) Guide(mark Mark) {
	r, s := mark.Area, mark.Style
	width := s.StrokeWidth
	if width == 0 {
		width = 4
	}
	col := s.Color
	if col == "" {
		col = "#FF9500"
	}
	stroke := func(points ...Point) { c.Paint(Op{Color: col, Points: points, Width: width}, Rect{}) }
	start := Point{X: r.X, Y: r.Y}
	switch mark.Kind {
	case Box, Circle:
		r = Rect{X: r.X - 10, Y: r.Y - 10, W: r.W + 20, H: r.H + 20}
		if r.Empty() {
			return
		}
		ar := c.Pixels(r)
		if mark.Kind == Box {
			if s.Fill != "" {
				draw.Draw(c.Image, ar, image.NewUniform(Color(s.Fill)), image.Point{}, draw.Src)
				c.Damage(ar)
			}
			stroke(Point{X: r.X, Y: r.Y}, Point{X: r.X + r.W, Y: r.Y}, Point{X: r.X + r.W, Y: r.Y + r.H}, Point{X: r.X, Y: r.Y + r.H}, Point{X: r.X, Y: r.Y})
		} else {
			mid := r.Mid()
			if s.Fill != "" {
				fill := image.NewUniform(Color(s.Fill))
				for y := ar.Min.Y; y < ar.Max.Y; y++ {
					dy := (c.Area.Y + (float64(y)+.5)/c.Scale - mid.Y) * 2 / r.H
					dx := math.Sqrt(max(0, 1-dy*dy)) * r.W / 2
					row := image.Rect(int((mid.X-dx-c.Area.X)*c.Scale), y, int((mid.X+dx-c.Area.X)*c.Scale), y+1)
					draw.Draw(c.Image, row, fill, image.Point{}, draw.Src)
				}
				c.Damage(ar)
			}
			points := make([]Point, 129)
			for i := range points {
				a := math.Pi * float64(i) / 64
				points[i] = Point{X: mid.X + math.Cos(a)*r.W/2, Y: mid.Y + math.Sin(a)*r.H/2}
			}
			stroke(points...)
		}
		start.Y = r.Y + r.H + 12
	case Line, Connector:
		end := Point{X: r.X + r.W, Y: r.Y + r.H}
		stroke(start, end)
		if length := math.Hypot(r.W, r.H); mark.Kind == Connector && length > 0 {
			f := min(.45, (12+2*width)/length)
			dx, dy := f*r.W, f*r.H
			stroke(Point{X: end.X - dx - .45*dy, Y: end.Y - dy + .45*dx}, end, Point{X: end.X - dx + .45*dy, Y: end.Y - dy - .45*dx})
		}
		start.Y += 12
	case Arrow:
		dx, dy := 1., 1.
		if r.X > c.Area.X+c.Area.W-120 {
			dx = -1
		}
		if r.Y > c.Area.Y+c.Area.H-120 {
			dy = -1
		}
		tail := Point{X: r.X + 70*dx, Y: r.Y + 70*dy}
		stroke(tail, start)
		stroke(Point{X: r.X + 22*dx, Y: r.Y + 4*dy}, start, Point{X: r.X + 4*dx, Y: r.Y + 22*dy})
		start = tail
	}
	if mark.Label == "" {
		return
	}
	size := s.FontSize
	if size <= 0 {
		size = 14
	}
	limit := c.Image.Bounds()
	maxWidth := c.Area.W - 32
	if s.Inside {
		limit = c.Pixels(r)
		maxWidth = r.W - 24
	} else if s.FontSize == 0 {
		maxWidth = min(320, maxWidth)
	}
	l := c.Layout(mark.Label, s.Font, size, max(1, maxWidth))
	defer l.Face.Close()
	w, h := float64(l.Width)/c.Scale, float64(l.Height)/c.Scale
	if s.Inside {
		start.X = r.Mid().X - w/2
		start.Y = r.Mid().Y - h/2
	} else {
		start.X = max(c.Area.X+8, min(start.X, c.Area.X+c.Area.W-w-12))
		start.Y = max(c.Area.Y+6, min(start.Y, c.Area.Y+c.Area.H-h-8))
	}
	if s.Background != "transparent" && (!s.Inside || s.Background != "") {
		bg := color.RGBA{A: 210}
		if s.Background != "" {
			bg = Color(s.Background)
		}
		b := c.Pixels(Rect{X: start.X - 8, Y: start.Y - 5, W: w + 16, H: h + 10}).Intersect(limit)
		draw.Draw(c.Image, b, image.NewUniform(bg), image.Point{}, draw.Over)
		c.Damage(b)
	}
	fg := color.RGBA{255, 255, 255, 255}
	if s.Color != "" {
		fg = Color(s.Color)
	}
	c.Print(l, Rect{X: start.X, Y: start.Y}, fg, limit, s.Inside)
}
