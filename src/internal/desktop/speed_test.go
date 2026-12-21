//go:build darwin

package desktop

import (
	"image"
	"strings"
	"testing"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/session"
)

// These measure our own part of the work, on the simulated Mac: macOS's and the
// apps' part is missing, so a real click takes longer.
//
//	go test -run '^$' -bench . ./src/internal/desktop

func benchDesktop(b *testing.B) (*Desktop, *fakeMac) {
	fake := newFake()
	desktop := New(Options{Images: true}, fake, session.New(nil))
	if _, err := desktop.See(false, 0); err != nil {
		b.Fatal(err)
	}
	return desktop, fake
}

// BenchmarkPointerToClick is from deciding on a place to the mouse button going up.
func BenchmarkPointerToClick(b *testing.B) {
	fake := newFake()
	for range b.N {
		click(fake, mac.Point{X: 130, Y: 110}, false, 1)
	}
}

// BenchmarkAct is a whole call: checks, click, waiting for the app to settle, and
// the next description of the screen.
func BenchmarkAct(b *testing.B) {
	desktop, _ := benchDesktop(b)
	step := []Step{ClickStep{Target: Target{HasID: true, ID: openButton}, Count: 1}}
	for range b.N {
		if result, err := desktop.Act(step, false, 0); err != nil || result.IsError {
			b.Fatal(result.Text, err)
		}
	}
}

func BenchmarkQuickCommand(b *testing.B) {
	for _, text := range []string{"scroll down", "click open", "switch to Other"} {
		b.Run(strings.ReplaceAll(text, " ", "_"), func(b *testing.B) {
			desktop, _ := benchDesktop(b)
			for range b.N {
				if _, done, err := desktop.Quick(text); !done || err != nil {
					b.Fatal(done, err)
				}
			}
		})
	}
}

// BenchmarkPicture is encoding a screen of 1512x982 for a model.
func BenchmarkPicture(b *testing.B) {
	frame := image.NewRGBA(image.Rect(0, 0, 1512, 982))
	for index := range frame.Pix {
		frame.Pix[index] = byte(index * index >> 8)
	}
	for range b.N {
		if encodeFrame(frame) == nil {
			b.Fatal("no picture")
		}
	}
}
