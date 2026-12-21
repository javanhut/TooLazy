//go:build darwin

package mac

import (
	"image"
	"image/color"
	"testing"
)

// inked is what the drawing looked like at each step of drawScenario.
var inked struct {
	paper                        Rect
	first, second, text, rubbed  Rect
	afterFirst, afterSecond      *image.RGBA
	afterText, afterRub, cleared *image.RGBA
	afterArea, afterClipped      *image.RGBA
	shownSecond                  float64
	shownSecondCount             int
}

// drawInk runs on the main thread, before the tests.
func drawInk() {
	paper := Rect{X: 1000, Y: 500, W: 400, H: 300} // a second display, say
	inked.paper = paper
	StartInk(paper, 2)
	read := func() *image.RGBA { return ReadInk(paper, 800, 600) }
	inked.first = DrawInk(Ink{Kind: InkStroke, Points: []Point{{X: 1050, Y: 550}, {X: 1150, Y: 550}}, Color: "#FF0000", Width: 2}, Rect{})
	inked.afterFirst = read()
	InkShown()
	inked.second = DrawInk(Ink{Kind: InkStroke, Points: []Point{{X: 1200, Y: 700}, {X: 1300, Y: 700}, {X: 1300, Y: 760}, {X: 1200, Y: 760}, {X: 1200, Y: 700}}, Color: "#0000FF", Width: 1.5}, Rect{})
	inked.shownSecond, inked.shownSecondCount = InkShown()
	inked.afterSecond = read()
	inked.text = DrawInk(Ink{Kind: InkText, Area: Rect{X: 1050, Y: 640}, Text: "Cache", Font: "mono", Size: 24, Color: "#00AA00"}, Rect{})
	inked.afterText = read()
	inked.rubbed = DrawInk(Ink{Kind: InkErase, Points: []Point{{X: 1090, Y: 540}, {X: 1090, Y: 560}}, Width: 10}, Rect{})
	inked.afterRub = read()
	DrawInk(Ink{Kind: InkErase, Area: inked.text}, Rect{})
	inked.afterArea = read()
	DrawInk(Ink{Kind: InkStroke, Points: []Point{{X: 1050, Y: 600}, {X: 1350, Y: 600}}, Color: "#FF0000", Width: 4}, Rect{X: 1100, Y: 580, W: 50, H: 40})
	inked.afterClipped = read()
	ClearInk(Rect{})
	inked.cleared = read()
}

// at is the color at a point on the paper.
func at(picture *image.RGBA, x, y float64) color.RGBA {
	return picture.RGBAAt(int((x-inked.paper.X)*2), int((y-inked.paper.Y)*2))
}

// changed counts the pixels that differ between two pictures outside an area.
func changed(a, b *image.RGBA, except Rect) int {
	count := 0
	for y := 0; y < a.Bounds().Dy(); y++ {
		for x := 0; x < a.Bounds().Dx(); x++ {
			point := Point{X: inked.paper.X + float64(x)/2, Y: inked.paper.Y + float64(y)/2}
			if !except.Contains(point) && a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				count++
			}
		}
	}
	return count
}

// TestInkAccumulates adds to the drawing without painting what's there again.
func TestInkAccumulates(t *testing.T) {
	if inked.afterFirst == nil || inked.cleared == nil {
		t.Fatal("nothing drawn")
	}
	if got := at(inked.afterFirst, 1100, 550); got.R < 200 || got.A < 200 {
		t.Errorf("the first stroke isn't there: %v", got)
	}
	if inked.first.W < 100 || inked.first.W > 106 || inked.first.H > 6 {
		t.Errorf("a thin stroke touched %+v", inked.first)
	}
	if got := at(inked.afterSecond, 1100, 550); got.R < 200 {
		t.Error("the first stroke went when the second was drawn")
	}
	if n := changed(inked.afterFirst, inked.afterSecond, inked.second); n != 0 {
		t.Errorf("%d pixels outside the new stroke changed", n)
	}
	if most := inked.second.W * inked.second.H; inked.shownSecondCount != 1 || inked.shownSecond > most+1 || most > 120*80 {
		t.Errorf("showed %.0f square points in %d parts for a %.0f stroke", inked.shownSecond, inked.shownSecondCount, most)
	}
	if got := at(inked.afterText, 1060, 652); got.A == 0 {
		var any bool
		for x := inked.text.X; x < inked.text.X+inked.text.W && !any; x++ {
			for y := inked.text.Y; y < inked.text.Y+inked.text.H; y++ {
				if c := at(inked.afterText, x, y); c.G > 100 && c.R < 80 {
					any = true
					break
				}
			}
		}
		if !any {
			t.Error("no green words")
		}
	}
	if inked.text.W < 50 || inked.text.H < 24 {
		t.Errorf("words touched only %+v", inked.text)
	}
	if n := changed(inked.afterSecond, inked.afterText, inked.text); n != 0 {
		t.Errorf("%d pixels outside the words changed", n)
	}
}

// TestInkErases rubs out parts, and only those.
func TestInkErases(t *testing.T) {
	if inked.afterRub == nil {
		t.Fatal("nothing drawn")
	}
	if got := at(inked.afterRub, 1090, 550); got.A != 0 {
		t.Errorf("not rubbed out: %v", got)
	}
	if got := at(inked.afterRub, 1060, 550); got.R < 200 {
		t.Error("rubbed out beyond the eraser")
	}
	if n := changed(inked.afterText, inked.afterRub, inked.rubbed); n != 0 {
		t.Errorf("%d pixels outside the eraser changed", n)
	}
	for x := inked.text.X; x < inked.text.X+inked.text.W; x++ {
		for y := inked.text.Y; y < inked.text.Y+inked.text.H; y++ {
			if at(inked.afterArea, x, y).A != 0 {
				t.Fatalf("words left at %v,%v", x, y)
			}
		}
	}
	if n := changed(inked.afterRub, inked.afterArea, inked.text); n != 0 || at(inked.afterArea, 1200, 730).A == 0 {
		t.Errorf("%d pixels outside the area changed, or the box went", n)
	}
	clip := Rect{X: 1100, Y: 580, W: 50, H: 40}
	if at(inked.afterClipped, 1120, 600).R < 200 || at(inked.afterClipped, 1300, 600).A != 0 {
		t.Error("a clipped stroke went beyond its clip")
	}
	if n := changed(inked.afterArea, inked.afterClipped, clip); n != 0 {
		t.Errorf("%d pixels outside the clip changed", n)
	}
	if at(inked.cleared, 1100, 550).A != 0 || at(inked.cleared, 1250, 700).A != 0 {
		t.Error("not cleared")
	}
}
