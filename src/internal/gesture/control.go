package gesture

import (
	"math"
	"time"
)

type Point struct{ X, Y float64 }

// Tool is what the hand works with. Sweeping goes through them in this order.
type Tool int

const (
	Pointer Tool = iota
	Pen
	Eraser
)

// Action is what the hand asks for in one picture.
type Action struct {
	Aim      Point // on the display, from 0 to 1
	Visible  bool  // there is an aim to show
	Click    bool
	Ink      bool // draw to Aim, or erase with the eraser
	Continue bool // from the last aim, instead of starting there
	Undo     bool // take back the last stroke, of either
	Open     bool // the palm is open, so a sweep may come
}

// Controller turns what a hand does into actions:
//
//   - The index finger alone aims.
//   - Thumb and index finger together click, or draw or erase for as long as they
//     touch.
//     That only counts right after aiming, so other hands and habits do nothing.
//   - An open palm stops everything at once. Swept to the right it picks the next
//     tool, to the left the one before, and down it takes back the last stroke.
type Controller struct {
	Tool       Tool
	Unmirrored bool // the camera doesn't face the person
	Margin     float64

	aim    Point
	trail  []aimed   // where it was a moment ago
	aiming time.Time // when that began
	aimed  time.Time // when it was last seen
	last   time.Time // any picture

	pinched   bool
	closed    time.Time // when the fingers met
	from      Point     // the finger then
	anchor    Point     // and what it aimed at
	triggered bool      // clicked, or began the stroke

	opened, swiped time.Time
	palm           Point
}

type aimed struct {
	at  time.Time
	aim Point
}

const (
	// A pinch counts after a moment of aiming, and until a moment after. The index
	// finger bends as it goes to the thumb, so it stops aiming before they meet.
	armAfter, armedFor = 150 * time.Millisecond, 400 * time.Millisecond
	// steady is how long fingers must touch.
	steady = 75 * time.Millisecond
	// beforePinch is how far back the aim is taken, from before the finger bent.
	beforePinch = 130 * time.Millisecond
	// lostFor is how long a hand can be missing, such as when it blurs.
	lostFor = 200 * time.Millisecond
	// Distances are in palm lengths. Fingers part later than they meet, so that a
	// pinch doesn't flicker.
	meet, part = 0.29, 0.44
	straight   = 0.18
	// A sweep, in parts of the picture: how far, how far aside at most, and how fast.
	sweep, aside = 0.23, 0.14
	sweepWithin  = 500 * time.Millisecond
	sweepAgain   = 800 * time.Millisecond
)

// Reset forgets the hand, but not which tool it had.
func (c *Controller) Reset() {
	*c = Controller{Tool: c.Tool, Unmirrored: c.Unmirrored, Margin: c.Margin, swiped: c.swiped}
}

func clamp(v float64) float64 { return max(0, min(1, v)) }

// Missing is for a picture without a hand. A short gap changes nothing.
func (c *Controller) Missing(now time.Time) Action {
	if c.last.IsZero() || now.Sub(c.last) > lostFor {
		c.Reset()
		return Action{}
	}
	return Action{Aim: c.aim, Visible: !c.aimed.IsZero()}
}

// Update takes the hand in the next picture, which is width by height.
func (c *Controller) Update(hand Hand, width, height int, now time.Time) Action {
	if now.Sub(c.last) > lostFor {
		c.Reset()
	}
	c.last = now
	place, shape := &hand.Joints, &hand.Shape
	if width <= 0 || height <= 0 || math.Hypot(place[0].X-place[9].X, place[0].Y-place[9].Y)+math.Hypot(place[5].X-place[17].X, place[5].Y-place[17].Y) < 16 {
		c.Reset()
		return Action{}
	}
	// Going by the shape in space, a finger that points at the camera is straight
	// too, though it looks short.
	size := max(shape[5].to(shape[17]), shape[0].to(shape[9])*0.8)
	extended := func(tip Joint) bool {
		return shape[tip].to(shape[0]) > shape[tip-2].to(shape[0])+size*straight
	}
	seen := func(joint Joint) Point {
		x := place[joint].X / float64(width)
		if !c.Unmirrored {
			x = 1 - x
		}
		return Point{x, place[joint].Y / float64(height)}
	}
	index, others := extended(IndexTip), 0
	for _, tip := range []Joint{12, 16, 20} {
		if extended(tip) {
			others++
		}
	}

	touching := shape[ThumbTip].to(shape[IndexTip]) / size
	if index && others == 3 && touching > part {
		return c.open(seen(MidBase), now)
	}
	c.opened = time.Time{}
	finger := seen(IndexTip)
	if touching < meet || c.pinched && touching < part {
		return c.pinch(finger, now)
	}
	if c.pinched { // let go: aim again before the next
		last := c.last
		c.Reset()
		c.last = last
	}
	if !index || others > 0 {
		if c.aimed.IsZero() || now.Sub(c.aimed) > armedFor {
			c.aiming, c.aimed, c.trail = time.Time{}, time.Time{}, nil
			return Action{}
		}
		return Action{Aim: c.aim, Visible: true} // perhaps about to pinch
	}
	// The middle of the picture covers the whole display, so the hand stays in view.
	to := Point{clamp((finger.X - c.Margin) / (1 - 2*c.Margin)), clamp((finger.Y - c.Margin) / (1 - 2*c.Margin))}
	if c.aiming.IsZero() {
		c.aiming, c.aim = now, to
	}
	// Hold still through trembling, and keep up with real movement.
	follow := min(0.8, 0.12+6*math.Hypot(to.X-c.aim.X, to.Y-c.aim.Y))
	c.aim.X += follow * (to.X - c.aim.X)
	c.aim.Y += follow * (to.Y - c.aim.Y)
	c.aimed = now
	c.trail = append(c.trail, aimed{now, c.aim})
	for len(c.trail) > 1 && now.Sub(c.trail[1].at) >= beforePinch {
		c.trail = c.trail[1:]
	}
	return Action{Aim: c.aim, Visible: true}
}

// open is an open palm: hands off, or a sweep.
func (c *Controller) open(palm Point, now time.Time) (action Action) {
	action.Open = true
	if c.opened.IsZero() || now.Sub(c.opened) > sweepWithin {
		c.opened, c.palm = now, palm
	}
	if across, down := palm.X-c.palm.X, palm.Y-c.palm.Y; now.Sub(c.swiped) > sweepAgain {
		switch {
		case math.Abs(across) > sweep && math.Abs(down) < aside:
			if across > 0 {
				c.Tool = min(c.Tool+1, Eraser)
			} else {
				c.Tool = max(c.Tool-1, Pointer)
			}
			c.swiped = now
		case down > sweep && math.Abs(across) < aside && c.Tool != Pointer:
			action.Undo, c.swiped = true, now
		}
	}
	c.pinched, c.aiming, c.aimed, c.trail = false, time.Time{}, time.Time{}, nil
	return action
}

// pinch is thumb and index finger together.
func (c *Controller) pinch(finger Point, now time.Time) Action {
	if !c.pinched {
		if c.aimed.IsZero() || now.Sub(c.aimed) > armedFor || c.aimed.Sub(c.aiming) < armAfter {
			return Action{}
		}
		c.pinched, c.closed, c.from, c.triggered = true, now, finger, false
		c.anchor = c.trail[0].aim
		c.aim = c.anchor
	}
	action := Action{Aim: c.aim, Visible: true}
	if now.Sub(c.closed) < steady {
		return action
	}
	if c.Tool != Pointer {
		// From where it aimed, moving as the hand does.
		c.aim = Point{clamp(c.anchor.X + (finger.X-c.from.X)/(1-2*c.Margin)), clamp(c.anchor.Y + (finger.Y-c.from.Y)/(1-2*c.Margin))}
		action.Aim, action.Ink, action.Continue = c.aim, true, c.triggered
	} else {
		action.Click = !c.triggered
	}
	c.triggered = true
	return action
}
