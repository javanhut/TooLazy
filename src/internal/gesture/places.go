package gesture

import (
	"math"
	"slices"
	"time"

	"toolazy/src/internal/geometry"
)

// Place is somewhere on the screen that a finger rested on, or drew a loop around.
type Place struct {
	At   geometry.Point // the middle, for a loop
	Area geometry.Rect  // what the loop is around, or empty
	Seen time.Time      // when the finger was last there
}

// Places remembers where a finger has been, so that someone can say "put this there"
// or draw a loop around something. Positions are in points on the screen.
type Places struct {
	path  []passed // the last few seconds, for loops
	rest  resting
	found []Place
}

type passed struct {
	at   geometry.Point
	when time.Time
}

// resting is a finger that may be staying where it is.
type resting struct {
	at          geometry.Point // on average
	count       float64
	since, last time.Time
	noted       bool // it's the latest place
}

const (
	// A finger rests once it has stayed this close for this long.
	restWithin, restFor = 30.0, 400 * time.Millisecond
	// Rests this close to each other are one place.
	samePlace = 60.0
	// A finger away for longer than this moves on, and doesn't come from where it was.
	awayFor = 400 * time.Millisecond
	// Places count for this long after the finger was last seen, and only the ones from
	// the last few seconds before that. Saying what to do, and understanding it, takes a
	// while.
	placesFor, placesBefore = 4 * time.Second, 6 * time.Second
	maxPlaces               = 4

	loopAtLeast, loopWithin = 500 * time.Millisecond, 3 * time.Second
	smallestLoop            = 50.0
	// roundness is how much of the box around it a loop fills. An ellipse fills 0.79,
	// and a triangle, such as from pointing at three things in turn, 0.5 at most.
	roundness = 0.62
)

// Add takes where the finger points now.
func (p *Places) Add(at geometry.Point, now time.Time) {
	if len(p.path) == 0 || now.Sub(p.path[len(p.path)-1].when) > awayFor {
		p.path = nil
	}
	if now.Sub(p.rest.last) > awayFor {
		p.rest = resting{}
	}
	p.path = append(p.path, passed{at, now})
	p.path = slices.DeleteFunc(p.path, func(one passed) bool { return now.Sub(one.when) > loopWithin })
	if area, began, ok := loop(p.path); ok {
		p.circle(area, began, now)
		return
	}

	r := &p.rest
	if r.count == 0 || distance(r.at, at) > restWithin {
		*r = resting{since: now}
	}
	r.count++
	r.at.X += (at.X - r.at.X) / r.count
	r.at.Y += (at.Y - r.at.Y) / r.count
	r.last = now
	if now.Sub(r.since) < restFor {
		return
	}
	if len(p.found) > 0 {
		last := &p.found[len(p.found)-1]
		inside := !last.Area.Empty() && grown(last.Area, 40).Contains(r.at)
		if r.noted || inside || last.Area.Empty() && distance(last.At, r.at) < samePlace {
			last.Seen, r.noted = now, true
			if last.Area.Empty() {
				last.At = r.at
			}
			return
		}
	}
	r.noted = true
	p.note(Place{At: r.at, Seen: now})
}

// circle notes a loop, instead of any rests that were a part of drawing it.
func (p *Places) circle(area geometry.Rect, began, now time.Time) {
	p.found = slices.DeleteFunc(p.found, func(one Place) bool {
		return one.Area.Empty() && !one.Seen.Before(began.Add(-time.Second)) && grown(area, 40).Contains(one.At)
	})
	if len(p.found) > 0 { // going around again
		last := &p.found[len(p.found)-1]
		if shared := last.Area.Intersection(area); shared.W*shared.H > min(area.W*area.H, last.Area.W*last.Area.H)/2 {
			p.found = p.found[:len(p.found)-1]
		}
	}
	p.path, p.rest = nil, resting{}
	p.note(Place{At: area.Mid(), Area: area, Seen: now})
}

func (p *Places) note(one Place) {
	p.found = append(p.found, one)
	if len(p.found) > maxPlaces {
		p.found = slices.Clone(p.found[1:])
	}
}

// Recent is where the finger has just been, in order. If it never rested, that's only
// where it points or last did.
func (p *Places) Recent(now time.Time) []Place {
	var latest Place
	if len(p.path) > 0 {
		last := p.path[len(p.path)-1]
		latest = Place{At: last.at, Seen: last.when}
	}
	if len(p.found) > 0 && p.found[len(p.found)-1].Seen.After(latest.Seen) {
		latest = p.found[len(p.found)-1]
	}
	if latest.Seen.IsZero() || now.Sub(latest.Seen) > placesFor {
		return nil
	}
	var recent []Place
	for _, one := range p.found {
		if latest.Seen.Sub(one.Seen) <= placesBefore {
			recent = append(recent, one)
		}
	}
	if len(recent) == 0 {
		return []Place{latest}
	}
	return recent
}

// loop finds a loop that ends at the end of a path: what it's around, and when it began.
func loop(path []passed) (area geometry.Rect, began time.Time, ok bool) {
	if len(path) < 8 {
		return area, began, false
	}
	end := path[len(path)-1]
	left, right, top, bottom := end.at.X, end.at.X, end.at.Y, end.at.Y
	length, doubled := 0.0, 0.0
	for index := len(path) - 2; index >= 0; index-- {
		from, to := path[index].at, path[index+1].at
		length += distance(from, to)
		doubled += (from.X-end.at.X)*(to.Y-end.at.Y) - (to.X-end.at.X)*(from.Y-end.at.Y)
		left, right, top, bottom = min(left, from.X), max(right, from.X), min(top, from.Y), max(bottom, from.Y)
		w, h := right-left, bottom-top
		if end.when.Sub(path[index].when) >= loopAtLeast && w >= smallestLoop && h >= smallestLoop &&
			distance(from, end.at) <= 0.12*length && math.Abs(doubled)/2 >= roundness*w*h {
			return geometry.Rect{X: left, Y: top, W: w, H: h}, path[index].when, true
		}
	}
	return area, began, false
}

func distance(a, b geometry.Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

func grown(r geometry.Rect, by float64) geometry.Rect {
	return geometry.Rect{X: r.X - by, Y: r.Y - by, W: r.W + 2*by, H: r.H + 2*by}
}
