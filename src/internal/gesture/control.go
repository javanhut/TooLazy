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
	Aiming   bool // the finger is really there now, not only a moment ago
	// Choosing is the tool that a sign is about to pick, and Progress how close that
	// is, from 0 to 1. Without a sign, that's 0.
	Choosing Tool
	Progress float64
}

// Controller turns what a hand does into actions:
//
//   - The index finger alone aims.
//   - Thumb and index finger together click, or draw or erase for as long as they
//     touch.
//     That only counts right after aiming, so other hands and habits do nothing.
//   - An open palm stops everything at once. Swept to the right it picks the next
//     tool, to the left the one before, and down it takes back the last stroke.
//   - Two fingers held up pick the pen, and three the eraser, from any tool. The
//     same sign again goes back to the pointer.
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

	// sign is how many fingers are held up, if that's for a tool, since signed, and
	// seen until signSeen. obeyed is whether it has picked one, so that it has to go
	// before it counts again.
	sign             int
	signed, signSeen time.Time
	obeyed           bool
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
	// A sign has to be held, as a hand that opens or closes looks like one for a
	// moment. It isn't over because a picture or two missed it.
	signFor, signGap = 350 * time.Millisecond, 120 * time.Millisecond
	// signAgain is how long it has to be gone before it counts again.
	signAgain = 300 * time.Millisecond
)

// Reset forgets the hand, but not which tool it had.
func (c *Controller) Reset() {
	*c = Controller{Tool: c.Tool, Unmirrored: c.Unmirrored, Margin: c.Margin, swiped: c.swiped,
		sign: c.sign, signed: c.signed, signSeen: c.signSeen, obeyed: c.obeyed}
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
	index, others, inOrder := extended(IndexTip), 0, true
	for before, tip := range []Joint{12, 16, 20} {
		if extended(tip) {
			inOrder = inOrder && others == before // no finger is left out between them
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
	if index && inOrder && others > 0 && others < 3 {
		return c.hold(others+1, now)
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
	return Action{Aim: c.aim, Visible: true, Aiming: true}
}

// hold is a sign for a tool: this many fingers held up.
func (c *Controller) hold(fingers int, now time.Time) (action Action) {
	c.aiming, c.aimed, c.trail = time.Time{}, time.Time{}, nil // the next pinch needs an aim
	gone := now.Sub(c.signSeen)
	if fingers != c.sign || gone > signAgain || !c.obeyed && gone > signGap {
		c.sign, c.signed, c.obeyed = fingers, now, false
	}
	c.signSeen = now
	if c.obeyed {
		return action
	}
	action.Choosing = Pen
	if fingers == 3 {
		action.Choosing = Eraser
	}
	if c.Tool == action.Choosing {
		action.Choosing = Pointer
	}
	action.Progress = min(1, float64(now.Sub(c.signed))/float64(signFor))
	if action.Progress == 1 {
		c.Tool, c.obeyed = action.Choosing, true
	}
	return action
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
	action := Action{Aim: c.aim, Visible: true, Aiming: true}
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
