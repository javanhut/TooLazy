//go:build darwin

package desktop

import (
	"strings"
	"testing"
	"toolazy/src/internal/mac"
)

func TestDirectDesktop(t *testing.T) {
	f := newFake()
	d := bench(t, f, Options{})
	_, done, err := d.Direct("Can you open up Other and then type hello then press Return")
	if !done || err != nil || f.front.Name != "Other" || f.focused.Info.Value != "hello then press Return" || len(f.did("key")) != 0 {
		t.Fatalf("unexpected sequence %v %v %q %q", done, err, f.focused.Info.Value, f.done)
	}
	if _, done, err := d.Direct("something unrecognized"); !done || err == nil {
		t.Fatal("attempted chat fallback")
	}
	if _, _, err := d.Direct("point at Open"); err != nil || len(f.did("move")) != 1 || len(f.did("click")) != 0 {
		t.Fatalf("pointer %v %q", err, f.done)
	}
}

func TestDirectStopsAtRefusal(t *testing.T) {
	f := newFake()
	d := bench(t, f, Options{PermissionMode: Strict})
	_, _, err := d.Direct("Open Terminal then press return then type should not happen")
	if err == nil || len(f.asked) != 1 || len(f.did("type")) != 0 || len(f.did("key")) != 0 {
		t.Fatalf("terminal approval: %v %q", err, f.done)
	}
	_, _, err = d.Direct("Open Other then click Send then type should not happen")
	if err == nil || !strings.Contains(err.Error(), "approve") || len(f.did("type")) != 0 {
		t.Fatalf("click approval: %v %q", err, f.done)
	}
}

func TestUniqueVisibleText(t *testing.T) {
	lines := []mac.PixelText{{Text: "Save as", X: 5, Y: 5}, {Text: "Save", X: 123, Y: 321}}
	if p, ok := uniqueLine(lines, "save"); !ok || p.X != 123 || p.Y != 321 {
		t.Fatal(p, ok)
	}
	if _, ok := uniqueLine(append(lines, lines[1]), "Save"); ok {
		t.Fatal("ambiguous match")
	}
}

func TestDirectClosesOnlyNamedWindow(t *testing.T) {
	f := newFake()
	d := bench(t, f, Options{})
	if _, _, err := d.Direct("I want you to close the Other."); err != nil || f.front.Name != "Other" || len(f.did("key")) != 1 {
		t.Fatalf("%v, %v", err, f.done)
	}
	f.focused.Dialog = 5
	for _, cmd := range []string{"close Other", "close Missing"} {
		if _, _, err := d.Direct(cmd); err == nil || len(f.did("key")) != 1 {
			t.Fatalf("%q: %v, %v", cmd, err, f.done)
		}
	}
}
