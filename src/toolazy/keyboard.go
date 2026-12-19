package main

import (
	"strings"
	"unicode/utf8"

	"toolazy/src/internal/mac"
)

// Chord is one key press: a physical key code plus the modifiers held with it.
type Chord struct {
	Name      string
	Code      KeyCode
	Modifiers Modifiers
}

// Modifiers is a set of CGEventFlags bits.
type Modifiers uint64

// Values of kCGEventFlagMask* from CoreGraphics' CGEventTypes.h.
const (
	modShift   Modifiers = 1 << 17 // kCGEventFlagMaskShift
	modControl Modifiers = 1 << 18 // kCGEventFlagMaskControl
	modAlt     Modifiers = 1 << 19 // kCGEventFlagMaskAlternate
	modCommand Modifiers = 1 << 20 // kCGEventFlagMaskCommand
	modFn      Modifiers = 1 << 23 // kCGEventFlagMaskSecondaryFn
)

var modifierParts = map[string]Modifiers{
	"cmd": modCommand, "command": modCommand, "meta": modCommand, "super": modCommand,
	"shift": modShift,
	"alt":   modAlt, "option": modAlt, "opt": modAlt,
	"ctrl": modControl, "control": modControl,
	"fn": modFn,
}

// namedKeys maps the key names a model may use to their virtual key codes.
var namedKeys = map[string]KeyCode{
	"return": keyReturn, "enter": keyKeypadEnter, "tab": keyTab, "space": keySpace,
	"delete": keyDelete, "backspace": keyDelete, "forwarddelete": keyForwardDelete,
	"escape": keyEscape, "esc": keyEscape,
	"up": keyUpArrow, "down": keyDownArrow, "left": keyLeftArrow, "right": keyRightArrow,
	"home": keyHome, "end": keyEnd, "pageup": keyPageUp, "pagedown": keyPageDown,
	"f1": keyF1, "f2": keyF2, "f3": keyF3, "f4": keyF4, "f5": keyF5, "f6": keyF6,
	"f7": keyF7, "f8": keyF8, "f9": keyF9, "f10": keyF10, "f11": keyF11, "f12": keyF12,
}

// layout maps a character to the key that types it, and whether Shift is needed.
// Key codes are physical positions, so shortcuts need the user's actual layout
// (AZERTY, Dvorak…); loadLayout fills it in.
var layout = map[string]layoutKey{}

type layoutKey struct {
	code  KeyCode
	shift bool
}

// loadLayout reads the keyboard layout in use. Call it on the main thread, before
// any other goroutine parses a chord.
func loadLayout() {
	if !mac.LoadKeyboard() {
		logf("Couldn't read the keyboard layout, so only named keys like return will work.")
		return
	}
	for _, shift := range []bool{false, true} {
		for code := range uint16(51) { // the keys that type characters
			text := mac.KeyText(code, shift)
			if utf8.RuneCountInString(text) != 1 {
				continue
			}
			if _, known := layout[text]; !known {
				layout[text] = layoutKey{KeyCode(code), shift}
			}
		}
	}
}

// parseChord turns something like "cmd+shift+s" into a chord.
func parseChord(text string) (Chord, error) {
	parts := strings.Split(strings.ReplaceAll(strings.ToLower(text), " ", ""), "+")
	// "cmd++" splits into ["cmd", "", ""]: the key is a literal plus.
	if len(parts) >= 2 && parts[len(parts)-1] == "" && parts[len(parts)-2] == "" {
		parts = append(parts[:len(parts)-2:len(parts)-2], "+")
	}
	last := parts[len(parts)-1]
	parts = parts[:len(parts)-1]
	if last == "" {
		return Chord{}, fail("Empty key \"%s\"", text)
	}
	var modifiers Modifiers
	for _, part := range parts {
		flag, ok := modifierParts[part]
		if !ok {
			return Chord{}, fail("Unknown modifier \"%s\" in \"%s\"", part, text)
		}
		modifiers |= flag
	}
	if code, ok := namedKeys[last]; ok {
		name := last
		if name == "backspace" {
			name = "delete"
		}
		return Chord{Name: name, Code: code, Modifiers: modifiers}, nil
	}
	if key, ok := layout[last]; ok {
		if key.shift {
			modifiers |= modShift
		}
		return Chord{Name: last, Code: key.code, Modifiers: modifiers}, nil
	}
	return Chord{}, fail("Unknown key \"%s\". Use names like return, tab, escape, up, or a single character.", last)
}
