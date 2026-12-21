//go:build darwin

package desktop

import (
	"time"

	"toolazy/src/internal/keyboard"
	"toolazy/src/internal/mac"
)

func pause(milliseconds int) { time.Sleep(time.Duration(milliseconds) * time.Millisecond) }

// moveTo moves the pointer, where the person can see it go.
func moveTo(on host, point mac.Point) {
	on.MoveMouse(point)
	on.Point(point, false)
}

func click(on host, point mac.Point, right bool, count int) {
	moveTo(on, point)
	pause(15)
	for number := 1; number <= count; number++ {
		on.MouseDown(point, right, number)
		on.Point(point, true)
		pause(15)
		on.MouseUp(point, right, number)
		pause(15)
	}
}

// drag moves gradually, because apps ignore a drag that jumps. check can end it.
func drag(on host, start, end mac.Point, check func() error) error {
	moveTo(on, start)
	pause(15)
	point := start
	defer func() { on.MouseUp(point, false, 1) }() // never leave the button held down
	on.MouseDown(start, false, 1)
	pause(80)
	const ticks = 20
	for tick := 1; tick <= ticks; tick++ {
		if err := check(); err != nil {
			return err
		}
		progress := float64(tick) / ticks
		point = mac.Point{X: start.X + (end.X-start.X)*progress, Y: start.Y + (end.Y-start.Y)*progress}
		on.DragMouse(point)
		on.Point(point, false)
		pause(12)
	}
	pause(80)
	return nil
}

func pressChord(on host, chord keyboard.Chord) {
	on.Key(uint16(chord.Code), uint64(chord.Modifiers), true)
	pause(8)
	on.Key(uint16(chord.Code), uint64(chord.Modifiers), false)
}

// typeLine types text without newlines and returns how many characters it typed.
// check is called before each one and can end it.
func typeLine(on host, text string, check func(index int) error) (int, error) {
	characters := mac.Characters(text)
	for index, character := range characters {
		if err := check(index); err != nil {
			return index, err
		}
		on.TypeCharacter(character)
		pause(3)
	}
	return len(characters), nil
}
