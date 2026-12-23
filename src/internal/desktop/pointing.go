//go:build darwin

package desktop

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"strings"
	"time"

	scaling "golang.org/x/image/draw"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
)

// Someone can point at things with their finger in the air, seen by the camera, and
// say "click this" or "put this there", or draw a loop around something. TooLazy then
// tells the model what they meant.

// Indicated is somewhere the person pointed.
type Indicated struct {
	At   mac.Point
	Area mac.Rect // what they drew a loop around, or empty
	Seen time.Time
}

// Situation is what a model should know as it starts a task: what's open, and
// whether the person is pointing. It holds on to where, because they may lower
// their hand before the model looks.
func (d *Desktop) Situation() string {
	d.newTask()
	d.pointed, d.closeUp = d.indicated(), false
	situation := d.OpenApps()
	switch len(d.pointed) {
	case 0:
	case 1:
		situation += " The user is pointing at something on the screen, which may be what they mean by words like this, that or here. The next look says what."
	default:
		situation += fmt.Sprintf(" The user pointed at %d places on the screen, one after another, which may be what they mean by words like this and there. The next look says what.", len(d.pointed))
	}
	if d.leftover != "" {
		situation += " " + d.leftover
		d.leftover = ""
	}
	return strings.TrimSpace(situation)
}

// newTask has what was pointed at for the task before no longer count.
func (d *Desktop) newTask() { d.pointedSince, d.taskBegan = d.taskBegan, time.Now() }

// indicated is what the person pointed at for this task.
func (d *Desktop) indicated() []Indicated {
	if d.Pointed == nil {
		return nil
	}
	return slices.DeleteFunc(d.Pointed(), func(one Indicated) bool { return !one.Seen.After(d.pointedSince) })
}

// pointingReach is how far beside a control a finger may point and still mean it,
// in points. Pointing in the air isn't exact.
const pointingReach = 40

// beside is how far a point is from an area, or 0 inside it.
func beside(at mac.Point, frame mac.Rect) float64 {
	return math.Hypot(max(frame.X-at.X, 0, at.X-frame.X-frame.W), max(frame.Y-at.Y, 0, at.Y-frame.Y-frame.H))
}

// pointingAt says what the person points at among the elements, or "". vague is
// whether the elements alone don't make that clear.
func (d *Desktop) pointingAt(elements []Element) (text string, vague bool) {
	// While they still point at the last place, the ones before it count too.
	if now := d.indicated(); len(now) > 0 {
		if len(d.pointed) == 0 || between(now[len(now)-1].At, d.pointed[len(d.pointed)-1].At) > pointingReach {
			d.pointed, d.closeUp = now, false
		}
	}
	d.pointed = slices.DeleteFunc(slices.Clone(d.pointed), func(one Indicated) bool { return !d.screen.Bounds.Contains(one.At) })
	var places []string
	for _, one := range d.pointed {
		said, clear := d.describe(one, elements)
		places = append(places, said)
		vague = vague || !clear
	}
	switch len(places) {
	case 0:
		return "", false
	case 1:
		if !d.pointed[0].Area.Empty() {
			return "The user drew a loop around " + places[0] + ".", vague
		}
		return "The user is pointing at " + places[0] + ".", vague
	}
	for index := range places {
		places[index] = fmt.Sprintf("(%d) %s", index+1, places[index])
	}
	return "The user pointed at these, in this order: " + strings.Join(places, "; ") +
		". Words like this and there probably mean them in the same order. If they only mean one, it's most likely the last.", vague
}

func between(a, b mac.Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// describe says what's at a place. clear is whether that's something with a name.
func (d *Desktop) describe(one Indicated, elements []Element) (text string, clear bool) {
	name := func(element Element) string {
		text := fmt.Sprintf("[%d]", element.ID)
		if label := phrase.Clipped(phrase.OneLine(element.Label), 40); label != "" {
			text += fmt.Sprintf(" %q", label)
		}
		return text
	}
	if area := one.Area.Intersection(d.screen.Bounds); !area.Empty() {
		text = fmt.Sprintf("the area from %s to %s", d.position(mac.Point{X: area.X, Y: area.Y}), d.position(mac.Point{X: area.X + area.W, Y: area.Y + area.H}))
		var inside []string
		for _, element := range elements {
			if area.Contains(element.Frame.Mid()) {
				inside = append(inside, name(element))
			}
		}
		if more := len(inside) - 12; more > 0 {
			inside = append(inside[:12], fmt.Sprintf("and %d more", more))
		}
		if len(inside) > 0 {
			text += ", with " + strings.Join(inside, ", ")
		}
		return text, false
	}
	var meant *Element
	nearest, smallest := math.Inf(1), math.Inf(1)
	for index, element := range elements {
		away, size := beside(one.At, element.Frame), element.Frame.W*element.Frame.H
		if away <= pointingReach && (away < nearest || away == nearest && size < smallest) {
			meant, nearest, smallest = &elements[index], away, size
		}
	}
	text = d.position(one.At)
	if meant == nil {
		return text, false
	}
	return text + ", which is " + name(*meant), meant.Label != ""
}

// clickThis are plain commands about what the person points at.
var clickThis = map[string]bool{
	"click this": true, "click that": true, "click it": true, "click here": true, "click there": true, "click on this": true, "click on that": true,
	"press this": true, "press that": true, "tap this": true, "tap that": true, "tap here": true, "click this button": true, "press this button": true,
}

// clickPointed clicks the control the person points at, without a model. done is false
// if it isn't certain which one that is, and then nothing has happened.
func (d *Desktop) clickPointed() (report string, done bool, err error) {
	places := d.indicated()
	if len(places) == 0 {
		return "", false, nil
	}
	seen, err := d.See(false, 0)
	if err != nil {
		return "", true, err
	}
	if d.last.app.PID == 0 {
		return "", true, notice.Errorf("%s", seen.Text)
	}
	id, ok := d.controlAt(places[len(places)-1])
	if !ok {
		d.last = observation{number: d.last.number} // the model hasn't seen it
		return "", false, nil
	}
	d.taskBegan = time.Now() // it's done with, so the next task doesn't start with it
	return d.quickAction(ClickStep{Target: Target{HasID: true, ID: id}, Count: 1})
}

// controlAt is the control at a place: the innermost one there, or else the only one
// close by.
func (d *Desktop) controlAt(one Indicated) (id int, ok bool) {
	if !one.Area.Empty() {
		return 0, false
	}
	smallest, near := math.Inf(1), []int{}
	for _, element := range d.last.elements {
		if !controlRoles[element.Role] {
			continue
		}
		size := element.Frame.W * element.Frame.H
		switch away := beside(one.At, element.Frame); {
		case away == 0 && size < smallest:
			id, ok, smallest = element.ID, true, size
		case away <= pointingReach:
			near = append(near, element.ID)
		}
	}
	if !ok && len(near) == 1 {
		return near[0], true
	}
	return id, ok
}

// MARK: Pictures of it

var ringColor = color.RGBA{R: 0xff, G: 0x2d, B: 0x55, A: 0xff}

// ring draws a circle in a picture.
func ring(on *image.RGBA, x, y, radius float64) {
	area := image.Rect(int(x-radius)-3, int(y-radius)-3, int(x+radius)+4, int(y+radius)+4).Intersect(on.Rect)
	for py := area.Min.Y; py < area.Max.Y; py++ {
		for px := area.Min.X; px < area.Max.X; px++ {
			if math.Abs(math.Hypot(float64(px)-x, float64(py)-y)-radius) <= 1.5 {
				on.SetRGBA(px, py, ringColor)
			}
		}
	}
}

// outline draws a box in a picture.
func outline(on *image.RGBA, area image.Rectangle) {
	for _, side := range []image.Rectangle{
		{Min: area.Min, Max: image.Pt(area.Max.X, area.Min.Y+2)}, {Min: image.Pt(area.Min.X, area.Max.Y-2), Max: area.Max},
		{Min: area.Min, Max: image.Pt(area.Min.X+2, area.Max.Y)}, {Min: image.Pt(area.Max.X-2, area.Min.Y), Max: area.Max},
	} {
		draw.Draw(on, side.Intersect(on.Rect), image.NewUniform(ringColor), image.Point{}, draw.Src)
	}
}

func (d *Desktop) pixels(area mac.Rect) image.Rectangle {
	left, top := d.screen.pixel(mac.Point{X: area.X, Y: area.Y})
	right, bottom := d.screen.pixel(mac.Point{X: area.X + area.W, Y: area.Y + area.H})
	return image.Rect(left, top, right, bottom)
}

// marked is a copy of the latest picture that shows where the person pointed.
func (d *Desktop) marked() *image.RGBA {
	frame := d.last.frame
	if frame == nil {
		return nil
	}
	copied := &image.RGBA{Pix: slices.Clone(frame.Pix), Stride: frame.Stride, Rect: frame.Rect}
	for _, one := range d.pointed {
		if !one.Area.Empty() {
			outline(copied, d.pixels(one.Area))
			continue
		}
		x, y := d.screen.pixel(one.At)
		ring(copied, float64(x), float64(y), 16)
	}
	return copied
}

// closeUps is what's around each place the person pointed at, enlarged, from top to
// bottom, or nil. What it's cut from is what the model could see anyway.
func (d *Desktop) closeUps() *image.RGBA {
	marked := d.marked()
	if marked == nil {
		return nil
	}
	const gap, times = 12, 2
	var cuts []image.Rectangle
	width, height := 0, -gap
	for _, one := range d.pointed {
		area := mac.Rect{X: one.At.X - 180, Y: one.At.Y - 120, W: 360, H: 240}
		if !one.Area.Empty() {
			w, h := max(one.Area.W+40, 240), max(one.Area.H+40, 160)
			area = mac.Rect{X: one.At.X - w/2, Y: one.At.Y - h/2, W: w, H: h}
		}
		cut := d.pixels(area).Intersect(marked.Rect)
		if cut.Empty() {
			continue
		}
		cuts = append(cuts, cut)
		width, height = max(width, cut.Dx()*times), height+cut.Dy()*times+gap
	}
	if len(cuts) == 0 {
		return nil
	}
	// No larger than a picture of the whole screen.
	shrink := min(1, float64(marked.Rect.Dx())/float64(width), float64(marked.Rect.Dx())/float64(height))
	size := func(length int) int { return max(1, int(float64(length)*shrink)) }
	sheet := image.NewRGBA(image.Rect(0, 0, size(width), size(height)))
	draw.Draw(sheet, sheet.Rect, image.NewUniform(color.RGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xff}), image.Point{}, draw.Src)
	top := 0
	for _, cut := range cuts {
		to := image.Rect(0, size(top), size(cut.Dx()*times), size(top+cut.Dy()*times))
		scaling.CatmullRom.Scale(sheet, to, marked, cut, draw.Src, nil)
		top += cut.Dy()*times + gap
	}
	return sheet
}
