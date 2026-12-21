//go:build darwin

package keyboard

import (
	"testing"
)

func TestParseChord(t *testing.T) {
	for text, want := range map[string]struct {
		name      string
		modifiers Modifiers
	}{
		"cmd+shift+S": {"s", Command | Shift},
		"cmd + a":     {"a", Command},
		"?":           {"?", Shift},
		"backspace":   {"delete", 0},
	} {
		if chord, err := Parse(text); err != nil || chord.Name != want.name || chord.Modifiers != want.modifiers {
			t.Errorf("%s: got %+v, %v", text, chord, err)
		}
	}
	if chord, err := Parse("cmd++"); err != nil || chord.Name != "+" {
		t.Errorf("cmd++: got %+v, %v", chord, err)
	}
	for _, text := range []string{"hyper+a", "", "cmd+banana"} {
		if chord, err := Parse(text); err == nil {
			t.Errorf("%q: accepted as %+v", text, chord)
		}
	}
}
