//go:build darwin

package mac

import (
	"errors"
	"math"
	"time"
	"unicode/utf16"
)

// LoadKeyboard reads the person's keyboard layout. Call it on the main thread.
func LoadKeyboard() bool { return nativeKeyboardLoad() != 0 }

// KeyText is what a key types, with or without Shift. Empty if nothing.
func KeyText(code uint16, shift bool) string {
	var text [32]byte
	nativeKeyChar(uint16(code), flag(shift), &text[0], int32(len(text)))
	return fromHost(&text[0])
}

func MoveMouse(p Point) { nativeMouseMove(float64(p.X), float64(p.Y)) }

func MouseDown(p Point, right bool, clicks int) {
	nativeMouseDown(float64(p.X), float64(p.Y), flag(right), int32(clicks))
}

func MouseUp(p Point, right bool, clicks int) {
	nativeMouseUp(float64(p.X), float64(p.Y), flag(right), int32(clicks))
}

func DragMouse(p Point) { nativeMouseDrag(float64(p.X), float64(p.Y)) }

// Scroll moves the content under the pointer, in points. Positive dy is down.
func Scroll(dx, dy float64) { nativeScroll(float64(dx), float64(dy)) }

// Key presses or releases a key with CGEventFlags modifiers held.
func Key(code uint16, modifiers uint64, down bool) {
	nativeKey(uint16(code), uint64(modifiers), flag(down))
}

// Characters splits text the way a person counts it, each as UTF-16 units.
func Characters(text string) [][]uint16 {
	units := utf16.Encode([]rune(text))
	if len(units) == 0 {
		return nil
	}
	lengths := make([]int32, len(units))
	count := nativeCharacters((*uint16)(&units[0]), int32(len(units)), &lengths[0])
	characters := make([][]uint16, 0, count)
	for _, length := range lengths[:count] {
		characters = append(characters, units[:length])
		units = units[length:]
	}
	return characters
}

// InsertText replaces the selection or inserts at the caret in a native field.
func (r Ref) InsertText(text string) (bool, error) {
	units := utf16.Encode([]rune(text))
	if len(units) == 0 {
		return true, nil
	}
	switch nativeInsertText(r.c(), (*uint16)(&units[0]), int32(len(units))) {
	case 0:
		return false, nil
	case 1:
		return true, nil
	default:
		return false, errors.New("could not confirm insertion at the cursor")
	}
}

// TypeCharacter types one of Characters' results, whatever the keyboard layout.
func TypeCharacter(units []uint16) {
	if len(units) > 0 {
		nativeTypeUtf16((*uint16)(&units[0]), int32(len(units)))
	}
}

// WatchUser starts watching the person's own input. Without it they couldn't
// interrupt, so nothing may act if it returns false.
func WatchUser() bool { return nativeUserStart() != 0 }

// Watching reports whether that still works, since macOS can switch it off.
func Watching() bool { return nativeUserWatching() != 0 }

// StopUser does what pressing Escape twice does.
func StopUser() { nativeUserStop() }

// ReleaseInputs lets go of any button or key still held down.
func ReleaseInputs() { nativeReleaseHeld() }

// UserIdle is how long ago the person last touched the mouse or keyboard.
func UserIdle() time.Duration {
	seconds := min(float64(nativeUserIdleSeconds()), time.Hour.Seconds())
	return time.Duration(seconds * float64(time.Second))
}

// UserStopped reports whether they pressed Escape twice.
func UserStopped() bool { return nativeUserCheck(float64(math.Inf(1))) == 1 }

// UserTookOver reports whether they used the mouse or keyboard since start.
func UserTookOver(start time.Time) bool { return nativeUserCheck(float64(seconds(start))) == 2 }

// ResumeUser forgets a stop, once they've allowed the AI to go on.
func ResumeUser() { nativeUserResume() }

// seconds is a time as the native side counts it: since 1970.
func seconds(t time.Time) float64 { return float64(t.UnixMicro()) / 1e6 }

func flag(on bool) int32 {
	if on {
		return 1
	}
	return 0
}
