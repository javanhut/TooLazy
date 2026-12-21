//go:build darwin

package desktop

import (
	"fmt"
	"math"
	"strings"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/phrase"
)

// Someone can point at something with their finger in the air, seen by the camera,
// and say "click this". TooLazy then tells the model what they meant.

// Situation is what a model should know as it starts a task: what's open, and
// whether the person is pointing. It holds on to where, because they may lower
// their hand before the model looks.
func (d *Desktop) Situation() string {
	d.pointed = nil
	situation := d.OpenApps()
	if d.Pointed != nil {
		if point, ok := d.Pointed(); ok {
			d.pointed = &point
			situation += " The user is pointing at something on the screen, which may be what they mean by words like this, that or here. The next look says what."
		}
	}
	return strings.TrimSpace(situation)
}

// pointingReach is how far beside a control a finger may point and still mean it,
// in points. Pointing in the air isn't exact.
const pointingReach = 40

// pointingAt says what the person points at among the elements, or "".
func (d *Desktop) pointingAt(elements []Element) string {
	if d.Pointed != nil {
		if point, ok := d.Pointed(); ok {
			d.pointed = &point
		}
	}
	if d.pointed == nil || !d.screen.Bounds.Contains(*d.pointed) {
		return ""
	}
	at := *d.pointed
	var meant *Element
	nearest, smallest := math.Inf(1), math.Inf(1)
	for index, element := range elements {
		frame := element.Frame
		away := math.Hypot(max(frame.X-at.X, 0, at.X-frame.X-frame.W), max(frame.Y-at.Y, 0, at.Y-frame.Y-frame.H))
		size := frame.W * frame.H
		if away <= pointingReach && (away < nearest || away == nearest && size < smallest) {
			meant, nearest, smallest = &elements[index], away, size
		}
	}
	text := fmt.Sprintf("The user is pointing at %s", d.position(at))
	if meant != nil {
		text += fmt.Sprintf(", which is [%d]", meant.ID)
		if label := phrase.Clipped(phrase.OneLine(meant.Label), 40); label != "" {
			text += fmt.Sprintf(" %q", label)
		}
	}
	return text + "."
}
