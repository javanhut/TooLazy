//go:build darwin

package desktop

import (
	"image"
	"strings"
	"testing"
)

// TestWithoutScreenRecording checks that most work goes on without pictures, and
// that the person is only asked for them once something needs one.
func TestWithoutScreenRecording(t *testing.T) {
	fake := newFake()
	fake.blind = true
	desktop := bench(t, fake, Options{Images: true})
	if result := CallTool(desktop, "see", map[string]any{}); result.IsError || result.JPEG != nil || !strings.Contains(result.Text, "Open") || strings.Count(result.Text, noPicture) != 1 {
		t.Errorf("a plain look: %+v", result)
	}
	for _, steps := range []string{`[{"do":"click","id":1}]`, `[{"do":"type","text":"hello"}]`, `[{"do":"scroll","dy":100}]`, `[{"do":"open","app":"Editor"},{"do":"click","id":1}]`} {
		if text, ok := act(t, desktop, steps); !ok || strings.Contains(text, "nothing has visibly changed") {
			t.Errorf("%s: %s", steps, text)
		}
	}
	if fake.askedSee != 0 || fake.started.ID != 0 {
		t.Errorf("asked %d times, captured %+v", fake.askedSee, fake.started)
	}

	before := len(fake.did("click"))
	if text, ok := act(t, desktop, `[{"do":"click","x":500,"y":500}]`); ok || !strings.Contains(text, "Use a number") {
		t.Errorf("a position nobody can check: %s", text)
	}
	if len(fake.did("click")) != before {
		t.Error("clicked at a position without checking it")
	}
	result := CallTool(desktop, "see", map[string]any{"image": true})
	if result.JPEG != nil || !strings.Contains(result.Text, "Screen Recording is off") {
		t.Errorf("a look with a picture: %+v", result)
	}
	if fake.askedSee != 1 {
		t.Errorf("asked %d times instead of once", fake.askedSee)
	}

	// Some Macs may allow it while we run.
	fake.blind = false
	if result := CallTool(desktop, "see", map[string]any{}); result.JPEG == nil || fake.started.ID == 0 || strings.Contains(result.Text, noPicture) {
		t.Errorf("allowed, but no default picture: %s", result.Text)
	}
	if result := CallTool(desktop, "see", map[string]any{"image": true}); result.JPEG == nil {
		t.Errorf("allowed, but no picture: %s", result.Text)
	}
}

// TestOpaqueAppAlone checks that having an app in front that draws its own interface,
// such as the terminal TooLazy was started from, isn't reason enough to ask.
func TestOpaqueAppAlone(t *testing.T) {
	fake := newFake()
	fake.blind, fake.elements = true, fake.elements[:2]
	desktop := bench(t, fake, Options{Images: true})
	result := CallTool(desktop, "see", map[string]any{})
	if fake.askedSee != 0 || strings.Count(result.Text, noPicture) != 1 {
		t.Errorf("asked %d times: %s", fake.askedSee, result.Text)
	}
}

// TestTextModelsNeverAskForPictures is about --no-images.
func TestTextModelsNeverAskForPictures(t *testing.T) {
	fake := newFake()
	fake.blind, fake.elements = true, fake.elements[:2] // few enough to need a picture
	desktop := bench(t, fake, Options{})
	CallTool(desktop, "see", map[string]any{"image": true})
	if fake.askedSee != 0 {
		t.Error("asked for a picture that the model can't use")
	}
}

type delayedFrame struct {
	*fakeMac
	misses int
}

func (f *delayedFrame) Frame(w, h int) *image.RGBA {
	if f.misses > 0 {
		f.misses--
		return nil
	}
	return f.fakeMac.Frame(w, h)
}

func TestDefaultWaitsForFrame(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{Images: true})
	d.host = &delayedFrame{fake, 1}
	if result := CallTool(d, "see", nil); result.JPEG == nil {
		t.Fatalf("first frame missing: %s", result.Text)
	}
}

func TestScreenshotAfterWake(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{Images: true})
	displays := fake.displays
	fake.displays = nil
	if got := CallTool(d, "see", nil); !got.IsError || !strings.Contains(got.Text, "unlock") || got.JPEG != nil {
		t.Fatal(got.Text)
	}
	fake.displays = displays
	if got := CallTool(d, "see", nil); got.IsError || got.JPEG == nil || fake.askedSee != 0 {
		t.Fatal(got.Text)
	}
}
