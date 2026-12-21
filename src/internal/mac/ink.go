//go:build darwin

package mac

import (
	"golang.org/x/image/draw"
	"image"
	"sync"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/surface"
)

type Ink = ink.Op
type InkKind = ink.Kind

const (
	InkStroke = ink.Stroke
	InkText   = ink.Text
	InkErase  = ink.Erase
)

var papers = map[Display]*surface.Paper{}
var current *surface.Paper
var largest float64
var updates int
var paperLock sync.Mutex

func displayFor(area Rect) Display {
	for _, display := range Displays() {
		if display.Bounds == area {
			return display
		}
	}
	return Display{Bounds: area, Scale: 1}
}
func PlaceInk(area Rect) {
	paperLock.Lock()
	defer paperLock.Unlock()
	display := displayFor(area)
	for id, old := range papers {
		if id.ID == display.ID && id != display {
			old.Window.Close()
			delete(papers, id)
		}
	}
	current = papers[display]
	if current == nil {
		current = &surface.Paper{Canvas: ink.New(area, display.Scale)}
		papers[display] = current
	}
}
func StartInk(area Rect, scale float64) {
	paperLock.Lock()
	defer paperLock.Unlock()
	current = &surface.Paper{Canvas: ink.New(area, scale)}
	largest, updates = 0, 0
}
func ensureInk() {
	if current.Window != nil || current.Err != nil {
		return
	}
	for _, p := range papers {
		if p == current {
			p.Window, p.Err = surface.Open(p.Area, p.Scale, -1)
			return
		}
	}
}
func InkError() error {
	paperLock.Lock()
	defer paperLock.Unlock()
	if current == nil {
		return nil
	}
	return current.Err
}
func DrawInk(op Ink, clip Rect) Rect {
	paperLock.Lock()
	defer paperLock.Unlock()
	if current == nil {
		return Rect{}
	}
	ensureInk()
	r := current.DrawInk(op, clip)
	if !r.Empty() {
		largest = max(largest, r.W*r.H)
		updates++
	}
	return r
}
func ClearInk(area Rect) {
	paperLock.Lock()
	defer paperLock.Unlock()
	if current != nil {
		current.ClearInk(area)
	}
}
func ShowNib(visible bool, at Point, col string) {
	paperLock.Lock()
	defer paperLock.Unlock()
	if current != nil {
		current.ShowNib(visible, at, col)
	}
}
func ReadInk(area Rect, w, h int) *image.RGBA {
	paperLock.Lock()
	defer paperLock.Unlock()
	if current == nil || w <= 0 || h <= 0 {
		return nil
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.NearestNeighbor.Scale(out, out.Bounds(), current.Image, current.Pixels(area), draw.Src, nil)
	return out
}
func InkShown() (float64, int) {
	paperLock.Lock()
	defer paperLock.Unlock()
	a, n := largest, updates
	largest, updates = 0, 0
	return a, n
}
