//go:build darwin

package desktop

import (
	"image"
	"strings"
	"unicode"
)

// patchChanged reports whether the picture around a pixel differs clearly between
// two frames. Small differences, such as a highlight or a blinking cursor, don't
// count.
func patchChanged(before, after *image.RGBA, x, y int) bool {
	const reach, shade, part = 10, 48, 3
	area := image.Rect(x-reach, y-reach, x+reach+1, y+reach+1).Intersect(before.Rect).Intersect(after.Rect)
	if area.Empty() {
		return true
	}
	changed := 0
	for row := area.Min.Y; row < area.Max.Y; row++ {
		for column := area.Min.X; column < area.Max.X; column++ {
			one, two := before.RGBAAt(column, row), after.RGBAAt(column, row)
			if apart(one.R, two.R) > shade || apart(one.G, two.G) > shade || apart(one.B, two.B) > shade {
				changed++
			}
		}
	}
	return changed*part > area.Dx()*area.Dy()
}

func apart(a, b uint8) int { return max(int(a), int(b)) - min(int(a), int(b)) }

// typingResult is what a field says about text typed into it.
type typingResult int

const (
	// typingUnknown means the field can't be read, like many terminals and web editors.
	typingUnknown typingResult = iota
	typingConfirmed
	typingWrong
)

// checkTyping compares a field from before and after typing. Apps tidy up
// quotes, spaces and punctuation, so only letters and digits are compared, and
// only text made of nothing else is compared as it is.
func checkTyping(before, after, typed string, longest int) typingResult {
	if len(after) >= longest || len(before) >= longest {
		return typingUnknown // cut off, so what was typed may be past the end
	}
	bare := func(text string) string {
		return strings.Map(func(symbol rune) rune {
			if unicode.IsLetter(symbol) || unicode.IsNumber(symbol) || unicode.IsMark(symbol) {
				return symbol
			}
			return -1
		}, text)
	}
	was, now, wanted := bare(before), bare(after), bare(typed)
	if wanted == "" {
		was, now, wanted = before, after, strings.TrimSpace(typed)
	}
	switch {
	case wanted == "":
		return typingUnknown
	case strings.Contains(now, wanted) && (after != before || was == wanted):
		// Typing over a selection with the same text changes nothing, and is fine.
		return typingConfirmed
	case after == before:
		return typingUnknown // it may not report what's in it
	default:
		return typingWrong
	}
}
