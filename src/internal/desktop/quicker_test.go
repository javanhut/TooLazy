//go:build darwin

package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/session"
)

// TestElementsReachedTwice lists a control once, though Chromium shows it by
// several paths, as Brave did with its toolbar four times over.
func TestElementsReachedTwice(t *testing.T) {
	back, reload := axNode("AXButton", "Back"), axNode("AXButton", "Reload")
	address := axNode("AXTextField", "Address and search bar")
	toolbar := axNode("AXToolbar", "", back, reload, address)
	window := axNode("AXWindow", "Brave", axNode("AXGroup", "", toolbar), axNode("AXGroup", "", axNode("AXGroup", "", toolbar)), toolbar)
	ids := map[*axFixture]int{back: 1, reload: 2, address: 3}
	r := elementReader{currentRows: map[int]rowTarget{}, deadline: time.Now().Add(readDeadline)}
	visitElements(&r, func(n *axFixture) int { return ids[n] }, window, window.info.Frame, 0, nil)
	var got []int
	for _, element := range r.output {
		got = append(got, element.ID)
	}
	if fmt.Sprint(got) != "[1 2 3]" {
		t.Fatalf("listed %v", got)
	}
}

// TestWaitEndsWhenSettled ends a wait for nothing in particular once the screen is
// still, and still waits out a wait for text.
func TestWaitEndsWhenSettled(t *testing.T) {
	fake := newFake()
	desktop := bench(t, fake, Options{Images: true})
	began := time.Now()
	if text, ok := act(t, desktop, `[{"do":"click","id":1},{"do":"wait","seconds":3}]`); !ok || !strings.Contains(text, "until the screen settled") {
		t.Fatal(text)
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("a still screen held a 3 second wait for %v", took)
	}

	t.Logf("still: %v", time.Since(began))
	// A screen that goes on changing, as while a page loads, is waited for.
	busy := time.Now().Add(700 * time.Millisecond)
	go func() {
		for time.Now().Before(busy) {
			fake.mu.Lock()
			fake.changed = time.Now()
			fake.mu.Unlock()
			pause(50)
		}
	}()
	began = time.Now()
	act(t, desktop, `[{"do":"wait","seconds":3}]`)
	t.Logf("busy: %v", time.Since(began))
	if took := time.Since(began); took < 700*time.Millisecond || took > 2*time.Second {
		t.Errorf("waited %v for a screen busy for 700 ms", took)
	}

	began = time.Now()
	if text, ok := act(t, desktop, `[{"do":"wait","seconds":0.4,"text":"never shown"}]`); ok || time.Since(began) < 400*time.Millisecond {
		t.Errorf("gave up on text early: %s", text)
	}

	// Without pictures there's nothing to go by but the time.
	fake.blind = true
	blind := bench(t, fake, Options{Images: true})
	began = time.Now()
	act(t, blind, `[{"do":"wait","seconds":0.4}]`)
	if took := time.Since(began); took < 400*time.Millisecond {
		t.Errorf("a blind wait ended after %v", took)
	}
}

func TestDefaultScreenshot(t *testing.T) {
	fake := newFake()
	desktop := bench(t, fake, Options{Images: true})
	if result := CallTool(desktop, "see", map[string]any{}); result.JPEG == nil {
		t.Error("no default picture for a labeled app")
	}
	if result := CallTool(desktop, "see", map[string]any{"image": true}); result.JPEG == nil {
		t.Error("no picture when asked for one")
	}
	for index := range fake.elements[:3] {
		fake.elements[index].Label = ""
	}
	if result := CallTool(desktop, "see", map[string]any{}); result.JPEG == nil {
		t.Error("no picture of an app whose controls say nothing")
	}
	if result := CallTool(desktop, "see", map[string]any{"image": false}); result.JPEG != nil {
		t.Error("image=false must suppress even automatic screenshots")
	}
	fake.elements = fake.elements[:2]
	for index := range fake.elements {
		fake.elements[index].Label = "Labeled"
	}
	if result := CallTool(desktop, "see", map[string]any{}); result.JPEG == nil {
		t.Error("no picture of an app that lists almost nothing")
	}
	if result := CallTool(bench(t, newFake(), Options{}), "see", map[string]any{"image": true}); result.JPEG != nil {
		t.Error("a picture for a model without vision")
	}
}

// TestOpenAppsListed tells the model which apps are open, of those it may use.
func TestOpenAppsListed(t *testing.T) {
	fake := newFake()
	desktop := bench(t, fake, Options{})
	if got := desktop.OpenApps(); got != `Open apps: "Editor", "Other", "Terminal".` {
		t.Errorf("got %s", got)
	}
	if result := CallTool(desktop, "see", map[string]any{}); !strings.Contains(result.Text, `Open apps: "Editor"`) {
		t.Errorf("not in the look: %s", result.Text)
	}
	limited := New(Options{Apps: []string{"Editor"}}, fake, session.New(nil))
	if got := limited.OpenApps(); got != `Open apps: "Editor".` {
		t.Errorf("off-limits apps told: %s", got)
	}
	fake.apps = map[int]mac.App{}
	if got := desktop.OpenApps(); got != "" {
		t.Errorf("with none: %s", got)
	}
}
