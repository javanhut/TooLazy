//go:build darwin

package desktop

import (
	"strings"
	"testing"

	"toolazy/src/internal/phrase"
)

func TestSpeakingUpEndsABatch(t *testing.T) {
	fake := newFake()
	desktop := bench(t, fake, Options{})
	desktop.session.Add("task")
	desktop.session.Next()
	fake.onDo = func(what string) {
		if strings.HasPrefix(what, "release") {
			desktop.session.Say("not that one")
		}
	}
	two := []Step{ClickStep{Target: Target{HasID: true, ID: openButton}, Count: 1}, ClickStep{Target: Target{HasID: true, ID: openButton}, Count: 1}}
	result, err := desktop.Act(two, false, 0)
	if err != nil || !result.IsError || len(fake.did("click")) != 1 || !strings.Contains(result.Text, "The user said something") {
		t.Errorf("%d clicks, %q, %v", len(fake.did("click")), result.Text, err)
	}
}

func TestQuickCommands(t *testing.T) {
	for text, want := range map[string]string{
		"scroll down":                   "scroll",
		"Scroll up a bit, please.":      "scroll",
		"press escape":                  "key 53",
		"switch to Other":               "open Other",
		"Open other.":                   "open Other",
		"click Open":                    "click {130 110}",
		phrase.TypeOrder + "a”":         "type a",
		"type a letter to Sam":          "", // these are for the model
		"open the letter from Sam":      "",
		"click the third one":           "",
		"go over my notes":              "",
		"scroll down and press Open":    "",
		"why did you click Open before": "",
	} {
		fake := newFake()
		desktop := bench(t, fake, Options{})
		before := len(fake.done)
		_, done, err := desktop.Quick(text)
		did := strings.Join(fake.done[before:], "; ")
		if done != (want != "") || err != nil || !strings.Contains(did, want) || (want == "" && did != "") {
			t.Errorf("%q: done %v, %v, did %q", text, done, err, did)
		}
	}
	// It's no way around approvals, spoken or not.
	fake := newFake()
	if _, done, err := bench(t, fake, Options{}).Quick("click send"); !done || err == nil || len(fake.asked) != 1 || len(fake.did("click")) != 0 {
		t.Errorf("Send: done %v, %v, asked %q, did %q", done, err, fake.asked, fake.done)
	}
	// Which one is meant isn't ours to guess.
	fake = newFake()
	fake.elements[3].Label = "Open"
	if _, done, _ := bench(t, fake, Options{}).Quick("click open"); done || len(fake.did("click")) != 0 {
		t.Error("picked one of two buttons with the same name")
	}
}

func TestReadScreenPointsWithoutMovingMouse(t *testing.T) {
	f := newFake()
	f.focused.Info.Value = "The sloth is typing."
	d := bench(t, f, Options{})
	var caption string
	d.Reading = func(s string) { caption = s }
	report, done, err := d.Quick("Read my screen.")
	if !done || err != nil || !strings.Contains(report, f.focused.Info.Value) || !strings.Contains(caption, "Reading") || len(f.paw) != 1 || len(f.did("move")) != 0 {
		t.Fatalf("report %q, caption %q, pointer %q, error %v", report, caption, f.paw, err)
	}
	f.focused.Info.Secure = true
	report, _, err = d.Quick("Read my screen.")
	if err != nil || strings.Contains(report, f.focused.Info.Value) {
		t.Fatalf("private field: %q, %v", report, err)
	}
}
