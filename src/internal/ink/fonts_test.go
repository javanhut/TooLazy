package ink

import "testing"

func TestFonts(t *testing.T) {
	if fontNamed("") != regular() || fontNamed("system") != regular() || fontNamed("mono") != mono() {
		t.Error("not the built-in fonts")
	}
	if fontNamed("No Such Font") != regular() {
		t.Error("an unknown font isn't the system font")
	}
	if fontFiles()["georgia"] == "" {
		t.Skip("Georgia isn't installed")
	}
	if fontNamed("Georgia") == regular() || fontNamed("georgia") != fontNamed("Georgia") || fontNamed("serif") == regular() {
		t.Error("an installed font isn't used")
	}
	canvas := New(Rect{W: 400, H: 100}, 1)
	if touched := canvas.Paint(Op{Kind: Text, Area: Rect{X: 5, Y: 5}, Text: "Clock", Font: "Georgia", Size: 30}, Rect{}); touched.W < 40 {
		t.Errorf("wrote %+v", touched)
	}
}
