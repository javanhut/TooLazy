//go:build darwin

package desktop

import (
	"math"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"toolazy/src/internal/mac"
)

// pinned is a mark, and the element it belongs to if there is one.
type pinned struct {
	mark    mac.Mark
	subject tracked
	// frame is where the subject was when the mark was last drawn.
	frame mac.Rect
	// missed counts looks in a row that didn't find the subject. A busy app can
	// fail to answer once.
	missed int
	// name is the part of the drawing this belongs to, if it has one. The model
	// changes, moves or removes a part by its name. A line has a pin per piece,
	// all with the same name.
	name string
	// link, if set, are the parts that this joins: its ends are worked out from
	// where they are, so it follows them.
	link [2]string
}

// marker keeps marks on what they point at: they move with it, hide while its
// app isn't in front, and go when it goes.
type marker struct {
	host host

	mu     sync.Mutex
	pins   []pinned
	shown  []mac.Mark
	until  time.Time
	follow bool // whether a goroutine is following
}

// put replaces all marks. They go away at until.
func (m *marker) put(pins []pinned, until time.Time) {
	m.update(pins, until, false)
}

// update replaces the drawing, or adds to it. Added parts take the place of the
// parts of the same name.
func (m *marker) update(pins []pinned, until time.Time, add bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if add && time.Now().Before(m.until) {
		pins = m.merge(pins)
		if m.until.After(until) {
			until = m.until
		}
	} else {
		m.release()
	}
	m.pins, m.until = pins, until
	m.step(time.Now())
	if len(m.pins) > 0 && !m.follow {
		m.follow = true
		go m.run()
	}
}

// merge is the drawing with pins added. The caller holds the lock.
func (m *marker) merge(added []pinned) []pinned {
	merged := slices.Clone(m.pins)
	for start := 0; start < len(added); {
		name := added[start].name
		end := start + 1
		for name != "" && end < len(added) && added[end].name == name {
			end++
		}
		group := added[start:end]
		start = end
		at := slices.IndexFunc(merged, func(pin pinned) bool { return name != "" && pin.name == name })
		if at < 0 {
			merged = append(merged, group...)
			continue
		}
		merged = slices.DeleteFunc(merged, func(pin pinned) bool {
			if pin.name == name && pin.subject != nil {
				pin.subject.Release()
			}
			return pin.name == name
		})
		merged = slices.Insert(merged, min(at, len(merged)), group...)
	}
	return merged
}

// names are the parts of the drawing on the screen.
func (m *marker) names() map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := map[string]bool{}
	if time.Now().Before(m.until) {
		for _, pin := range m.pins {
			if pin.name != "" {
				names[pin.name] = true
			}
		}
	}
	return names
}

// remove takes parts away, and what joins them, and returns the names it didn't
// find.
func (m *marker) remove(names []string) (missing []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, name := range names {
		found := false
		m.pins = slices.DeleteFunc(m.pins, func(pin pinned) bool {
			gone := pin.name == name || pin.link[0] == name || pin.link[1] == name
			if pin.name == name {
				found = true
			}
			if gone && pin.subject != nil {
				pin.subject.Release()
			}
			return gone
		})
		if !found {
			missing = append(missing, name)
		}
	}
	m.step(time.Now())
	return missing
}

// move shifts a part by dx, dy points, and reports whether there is one by that
// name. What joins it follows.
func (m *marker) move(name string, dx, dy float64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for index := range m.pins {
		if m.pins[index].name == name {
			m.pins[index].mark.Area.X += dx
			m.pins[index].mark.Area.Y += dy
			found = true
		}
	}
	m.step(time.Now())
	return found
}

func (m *marker) release() {
	for _, pin := range m.pins {
		if pin.subject != nil {
			pin.subject.Release()
		}
	}
	m.pins = nil
}

func (m *marker) run() {
	for {
		pause(100)
		m.mu.Lock()
		m.step(time.Now())
		if len(m.pins) == 0 {
			m.follow = false
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()
	}
}

// step brings the drawing up to date. The caller holds the lock.
func (m *marker) step(now time.Time) {
	if !now.Before(m.until) {
		m.release()
	}
	front, _ := m.host.FrontApp()
	kept := m.pins[:0]
	visible := make([]bool, 0, len(m.pins))
	for _, pin := range m.pins {
		if pin.subject == nil {
			kept, visible = append(kept, pin), append(visible, true)
			continue
		}
		frame, ok := pin.subject.Frame()
		if !ok || frame.Empty() {
			if pin.missed++; pin.missed >= 3 {
				pin.subject.Release()
				continue
			}
			frame = pin.frame
		} else {
			pin.missed = 0
		}
		pin.mark.Area.X += frame.X - pin.frame.X
		pin.mark.Area.Y += frame.Y - pin.frame.Y
		if pin.mark.Kind == mac.Circle || pin.mark.Kind == mac.Box {
			pin.mark.Area.W, pin.mark.Area.H = frame.W, frame.H
		}
		pin.frame = frame
		kept = append(kept, pin)
		visible = append(visible, pin.subject.PID() == front.PID && pin.missed == 0)
	}
	m.pins = kept

	// Where each part is now, for what joins them.
	parts := map[string]part{}
	for index, pin := range m.pins {
		if pin.name == "" || pin.link[0] != "" || !visible[index] {
			continue
		}
		if was, ok := parts[pin.name]; ok {
			parts[pin.name] = was.with(pin.mark)
		} else {
			parts[pin.name] = partOf(pin.mark)
		}
	}
	var marks []mac.Mark
	for index, pin := range m.pins {
		switch {
		case pin.link[0] != "":
			marks = append(marks, joining(pin.mark, parts[pin.link[0]], parts[pin.link[1]])...)
		case visible[index]:
			marks = append(marks, pin.mark)
		}
	}
	if !slices.Equal(marks, m.shown) {
		m.shown = marks
		m.host.Show(marks)
	}
}

// MARK: Joining parts

// part is the area a named part of a drawing covers, as drawn.
type part struct {
	area  mac.Rect
	round bool // a circle, so a line meets its edge
	found bool
}

func partOf(mark mac.Mark) part {
	area := mark.Area
	switch mark.Kind {
	case mac.Circle, mac.Box:
		area = mac.Rect{X: area.X - 10, Y: area.Y - 10, W: area.W + 20, H: area.H + 20} // drawn 10 points outside
	case mac.Line, mac.Connector:
		area = mac.Rect{X: min(area.X, area.X+area.W), Y: min(area.Y, area.Y+area.H), W: math.Abs(area.W), H: math.Abs(area.H)}
	case mac.Text:
		// Its size isn't known here; this is about how a caption comes out.
		area.W = float64(min(utf8.RuneCountInString(mark.Label), 40))*8 + 16
		area.H = 28
	}
	return part{area: area, round: mark.Kind == mac.Circle, found: true}
}

// with is the part grown to also cover another piece of it, as for a line.
func (p part) with(mark mac.Mark) part {
	other := partOf(mark).area
	left, top := min(p.area.X, other.X), min(p.area.Y, other.Y)
	right, bottom := max(p.area.X+p.area.W, other.X+other.W), max(p.area.Y+p.area.H, other.Y+other.H)
	return part{area: mac.Rect{X: left, Y: top, W: right - left, H: bottom - top}, found: true}
}

// edge is where a line from the middle of a part toward a point leaves it.
func (p part) edge(toward mac.Point) mac.Point {
	mid := p.area.Mid()
	dx, dy := toward.X-mid.X, toward.Y-mid.Y
	halfW, halfH := p.area.W/2, p.area.H/2
	if (dx == 0 && dy == 0) || halfW <= 0 && halfH <= 0 {
		return mid
	}
	var scale float64
	if p.round && halfW > 0 && halfH > 0 {
		scale = 1 / math.Sqrt((dx/halfW)*(dx/halfW)+(dy/halfH)*(dy/halfH))
	} else {
		scale = math.Inf(1)
		if dx != 0 {
			scale = halfW / math.Abs(dx)
		}
		if dy != 0 {
			scale = min(scale, halfH/math.Abs(dy))
		}
	}
	scale = min(scale, 1)
	return mac.Point{X: mid.X + dx*scale, Y: mid.Y + dy*scale}
}

// joining draws a line or arrow from one part to another, edge to edge, with its
// words in the middle. Nothing is drawn while either isn't on the screen.
func joining(style mac.Mark, from, to part) []mac.Mark {
	if !from.found || !to.found {
		return nil
	}
	start, end := from.edge(to.area.Mid()), to.edge(from.area.Mid())
	// A little gap, so an arrowhead isn't lost in an outline.
	if length := math.Hypot(end.X-start.X, end.Y-start.Y); length > 16 {
		ux, uy := (end.X-start.X)/length, (end.Y-start.Y)/length
		start = mac.Point{X: start.X + ux*4, Y: start.Y + uy*4}
		end = mac.Point{X: end.X - ux*6, Y: end.Y - uy*6}
	}
	line := style
	line.Label = ""
	line.Area = mac.Rect{X: start.X, Y: start.Y, W: end.X - start.X, H: end.Y - start.Y}
	marks := []mac.Mark{line}
	if style.Label != "" {
		mid := mac.Point{X: (start.X + end.X) / 2, Y: (start.Y + end.Y) / 2}
		width := float64(min(utf8.RuneCountInString(style.Label), 40)) * 7
		marks = append(marks, mac.Mark{Kind: mac.Text, Area: mac.Rect{X: mid.X - width/2, Y: mid.Y - 12}, Label: style.Label,
			Style: mac.Style{Color: style.Style.Color, Font: style.Style.Font, FontSize: style.Style.FontSize}})
	}
	return marks
}
