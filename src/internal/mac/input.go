package mac

// #include "mac.h"
import "C"

import (
	"errors"
	"math"
	"time"
	"unicode/utf16"
)

// LoadKeyboard reads the person's keyboard layout. Call it on the main thread.
func LoadKeyboard() bool { return C.tl_keyboard_load() != 0 }

// KeyText is what a key types, with or without Shift. Empty if nothing.
func KeyText(code uint16, shift bool) string {
	var text [32]C.char
	C.tl_key_char(C.uint16_t(code), flag(shift), &text[0], C.int(len(text)))
	return C.GoString(&text[0])
}

func MoveMouse(p Point) { C.tl_mouse_move(C.double(p.X), C.double(p.Y)) }

func MouseDown(p Point, right bool, clicks int) {
	C.tl_mouse_down(C.double(p.X), C.double(p.Y), flag(right), C.int(clicks))
}

func MouseUp(p Point, right bool, clicks int) {
	C.tl_mouse_up(C.double(p.X), C.double(p.Y), flag(right), C.int(clicks))
}

func DragMouse(p Point) { C.tl_mouse_drag(C.double(p.X), C.double(p.Y)) }

// Scroll moves the content under the pointer, in points. Positive dy is down.
func Scroll(dx, dy float64) { C.tl_scroll(C.double(dx), C.double(dy)) }

// Key presses or releases a key with CGEventFlags modifiers held.
func Key(code uint16, modifiers uint64, down bool) {
	C.tl_key(C.uint16_t(code), C.uint64_t(modifiers), flag(down))
}

// Characters splits text the way a person counts it, each as UTF-16 units.
func Characters(text string) [][]uint16 {
	units := utf16.Encode([]rune(text))
	if len(units) == 0 {
		return nil
	}
	lengths := make([]C.int, len(units))
	count := C.tl_characters((*C.uint16_t)(&units[0]), C.int(len(units)), &lengths[0])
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
	switch C.tl_insert_text(r.c(), (*C.uint16_t)(&units[0]), C.int(len(units))) {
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
		C.tl_type_utf16((*C.uint16_t)(&units[0]), C.int(len(units)))
	}
}

// WatchUser starts watching the person's own input. Without it they couldn't
// interrupt, so nothing may act if it returns false.
func WatchUser() bool { return C.tl_user_start() != 0 }

// Watching reports whether that still works, since macOS can switch it off.
func Watching() bool { return C.tl_user_watching() != 0 }

// StopUser does what pressing Escape twice does.
func StopUser() { C.tl_user_stop() }

// ReleaseInputs lets go of any button or key still held down.
func ReleaseInputs() { C.tl_release_held() }

// UserIdle is how long ago the person last touched the mouse or keyboard.
func UserIdle() time.Duration {
	seconds := min(float64(C.tl_user_idle_seconds()), time.Hour.Seconds())
	return time.Duration(seconds * float64(time.Second))
}

// UserStopped reports whether they pressed Escape twice.
func UserStopped() bool { return C.tl_user_check(C.double(math.Inf(1))) == 1 }

// UserTookOver reports whether they used the mouse or keyboard since start.
func UserTookOver(start time.Time) bool { return C.tl_user_check(C.double(seconds(start))) == 2 }

// ResumeUser forgets a stop, once they've allowed the AI to go on.
func ResumeUser() { C.tl_user_resume() }

// seconds is a time as the native side counts it: since 1970.
func seconds(t time.Time) float64 { return float64(t.UnixMicro()) / 1e6 }

func flag(on bool) C.int {
	if on {
		return 1
	}
	return 0
}
