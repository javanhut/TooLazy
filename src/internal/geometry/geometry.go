package geometry

// Point is a position in global points, with the origin at the top left.
type Point struct{ X, Y float64 }

// Rect is an area in the same space as Point.
type Rect struct{ X, Y, W, H float64 }

// Mid is the middle of the area.
func (r Rect) Mid() Point { return Point{r.X + r.W/2, r.Y + r.H/2} }

// Empty reports whether the area covers nothing.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Contains reports whether a point is inside. The right and bottom edges aren't.
func (r Rect) Contains(p Point) bool {
	return p.X >= r.X && p.X < r.X+r.W && p.Y >= r.Y && p.Y < r.Y+r.H
}

// Intersection is the area both share, or the zero Rect when they don't overlap.
func (r Rect) Intersection(other Rect) Rect {
	x, y := max(r.X, other.X), max(r.Y, other.Y)
	shared := Rect{x, y, min(r.X+r.W, other.X+other.W) - x, min(r.Y+r.H, other.Y+other.H) - y}
	if shared.Empty() {
		return Rect{}
	}
	return shared
}
