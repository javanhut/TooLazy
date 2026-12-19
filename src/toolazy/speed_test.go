package main

import (
	"context"
	"image"
	"os"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

// These measure our own part of the work, on the simulated Mac: macOS's and the
// apps' part is missing, so a real click takes longer.
//
//	go test -run '^$' -bench . ./src/toolazy

func benchDesktop(b *testing.B) (*Desktop, *fakeMac) {
	fake := newFake()
	desktop := newDesktop(Options{Images: true}, fake, newSession(nil))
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

// TestLocalModel has a real model on this Mac use the simulated one, in both
// formats its server speaks. It only runs when asked for, needs a model that's
// already there, and refuses one that doesn't provably run here:
//
//	TOOLAZY_LOCAL_MODEL=gemma4:latest go test -run LocalModel -v ./src/toolazy
func TestLocalModel(t *testing.T) {
	model := os.Getenv("TOOLAZY_LOCAL_MODEL")
	if model == "" {
		t.Skip("set TOOLAZY_LOCAL_MODEL to a model that's installed")
	}
	for _, kind := range []string{openAI, claude} {
		t.Run(kind, func(t *testing.T) {
			parsed := command{provider: kind, baseURL: ollamaURL, model: model, local: true, options: Options{Images: true}}
			if err := settle(context.Background(), &parsed); err != nil {
				t.Fatal(err)
			}
			fake := newFake()
			fake.answer = func() mac.Answer { return mac.Declined }
			desktop := newDesktop(parsed.options, fake, newSession(nil))
			requests, drew := 0, false
			chat, err := newChat(parsed, &requests)
			if err != nil {
				t.Fatal(err)
			}
			agent := newAgent(chat, model, &requests, 12, func(name string, arguments map[string]any) ToolResult {
				result := callTool(desktop, name, arguments)
				drew = drew || name == "show" && !result.IsError
				return result
			})
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			text, err := agent.Run(ctx, "Click the button called Open. After that, draw a circle around the button called Zoom for me, with a short label. Then you're done.")
			desktop.marks.put(nil, time.Time{})
			t.Logf("%s: %v\nsaid: %s\n%v", model, err, clipped(text, 300), agent.Last)
			if clicks := fake.did("click"); len(clicks) == 0 || clicks[0] != "click {130 110}" || !drew {
				t.Errorf("clicked %q, drew %v", clicks, drew)
			}
		})
	}
}
