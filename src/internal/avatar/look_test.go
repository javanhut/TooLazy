//go:build darwin

package avatar

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"toolazy/src/internal/session"
)

func TestLookLimits(t *testing.T) {
	for _, test := range []struct {
		arguments map[string]any
		want      Look
		problem   string
	}{
		{map[string]any{"size": json.Number("28")}, Look{"system", 28, "#FFFFFF", "#000000"}, ""},
		{map[string]any{"size": json.Number("28.3")}, Look{"system", 28.5, "#FFFFFF", "#000000"}, ""},
		{map[string]any{"size": json.Number("80")}, DefaultLook, "12 to 48"},
		{map[string]any{"size": json.Number("6")}, DefaultLook, "12 to 48"},
		{map[string]any{"size": "big"}, DefaultLook, "12 to 48"},
		{map[string]any{"font": "Serif"}, Look{"serif", 21, "#FFFFFF", "#000000"}, ""},
		{map[string]any{"font": "Avenir Next"}, Look{"Avenir Next", 21, "#FFFFFF", "#000000"}, ""},
		{map[string]any{"font": "  "}, DefaultLook, "font must be"},
		{map[string]any{"color": "#ffd60a", "background": "#1c2a4a"}, Look{"system", 21, "#FFD60A", "#1C2A4A"}, ""},
		{map[string]any{"color": "yellow"}, DefaultLook, "#RRGGBB"},
		{map[string]any{"color": "#111111"}, DefaultLook, "hard to read"}, // on black
		{map[string]any{"background": "#FFFFFF"}, DefaultLook, "hard to read"},
		{map[string]any{"background": "#FFFFFF", "color": "#000000"}, Look{"system", 21, "#000000", "#FFFFFF"}, ""},
		{map[string]any{"color": nil, "size": nil}, DefaultLook, ""}, // some models send null for what they leave out
	} {
		got, err := DefaultLook.Changed(test.arguments)
		if test.problem != "" {
			if err == nil || !strings.Contains(err.Error(), test.problem) {
				t.Errorf("%v: got %v, %v", test.arguments, got, err)
			}
			continue
		}
		if err != nil || got != test.want {
			t.Errorf("%v: got %v, %v", test.arguments, got, err)
		}
	}
	big := Look{"mono", 40, "#000000", "#FFFFFF"}
	if got, err := big.Changed(map[string]any{"reset": true}); err != nil || got != DefaultLook {
		t.Errorf("reset: %v, %v", got, err)
	}
	if got, err := big.Changed(map[string]any{"reset": true, "size": json.Number("30")}); err != nil || got != (Look{"system", 30, "#FFFFFF", "#000000"}) {
		t.Errorf("reset with a size: %v, %v", got, err)
	}
}

func TestContrast(t *testing.T) {
	if got := contrast("#FFFFFF", "#000000"); got < 20.9 || got > 21.1 {
		t.Errorf("white on black: %v", got)
	}
	if got := contrast("#777777", "#777777"); got != 1 {
		t.Errorf("the same color: %v", got)
	}
	if got := contrast("#767676", "#FFFFFF"); got < 4.5 || got > 4.6 {
		t.Errorf("the darkest gray that passes: %v", got)
	}
}

// TestRestyle changes the look at once, keeps it between sessions, and changes
// nothing if the screen can't show it.
func TestRestyle(t *testing.T) {
	folder := t.TempDir()
	var shown []Look
	sloth := &Avatar{Session: session.New(nil),
		Apply: func(look Look) error {
			if look.Font == "Missing Font" {
				return errors.New("No font named “Missing Font” is installed.")
			}
			shown = append(shown, look)
			return nil
		},
		Keep: func(look Look) error { return SaveLook(folder, look) },
	}
	if got := sloth.Restyle(map[string]any{"size": json.Number("32"), "color": "#FFD60A"}); got.IsError || !strings.Contains(got.Text, "32 points") {
		t.Fatal(got.Text)
	}
	want := Look{"system", 32, "#FFD60A", "#000000"}
	if len(shown) != 1 || shown[0] != want || sloth.Look() != want {
		t.Fatalf("shown %v, now %v", shown, sloth.Look())
	}
	if got := sloth.Restyle(map[string]any{"font": "Missing Font"}); !got.IsError || !strings.Contains(got.Text, "Nothing was changed") || sloth.Look() != want {
		t.Fatalf("%s: now %v", got.Text, sloth.Look())
	}
	if got := sloth.Restyle(map[string]any{"size": json.Number("99")}); !got.IsError || len(shown) != 1 {
		t.Fatalf("out of bounds: %s", got.Text)
	}

	// The next session.
	if look, err := LoadLook(folder); err != nil || look != want {
		t.Fatalf("remembered %v, %v", look, err)
	}
	if got := sloth.Restyle(map[string]any{"reset": true}); got.IsError || sloth.Look() != DefaultLook {
		t.Fatal(got.Text)
	}
	if _, err := os.Stat(filepath.Join(folder, lookFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the default is kept as a file: %v", err)
	}
	if look, err := LoadLook(folder); err != nil || look != DefaultLook {
		t.Errorf("after a reset: %v, %v", look, err)
	}
}

func TestBrokenLookFile(t *testing.T) {
	folder := t.TempDir()
	for _, data := range []string{"{oops", `{"size":500}`, `{"color":"#000000"}`} {
		os.WriteFile(filepath.Join(folder, lookFile), []byte(data), 0o600)
		if look, err := LoadLook(folder); err == nil || look != DefaultLook {
			t.Errorf("%s: %v, %v", data, look, err)
		}
	}
}
