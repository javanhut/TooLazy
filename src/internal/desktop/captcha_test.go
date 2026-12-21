//go:build darwin

package desktop

import (
	"strings"
	"sync"
	"testing"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/session"
)

// withCaptcha puts a reCAPTCHA on the simulated page: elements 6 to 8.
func withCaptcha(fake *fakeMac) {
	for _, info := range []mac.Info{
		{Role: "AXCheckBox", Label: "I'm not a robot", Frame: mac.Rect{X: 100, Y: 400, W: 24, H: 24}, Enabled: true},
		{Role: roleText, Label: "reCAPTCHA", Frame: mac.Rect{X: 300, Y: 400, W: 60, H: 16}, Enabled: true},
		{Role: "AXButton", Label: "Get an audio challenge", Frame: mac.Rect{X: 300, Y: 430, W: 24, H: 24}, Enabled: true},
	} {
		fake.elements = append(fake.elements, newElement(len(fake.elements)+1, info, info.Frame))
	}
}

const robotBox = 6

func TestCaptchaFound(t *testing.T) {
	fake := newFake()
	if found := captchaIn(fake.elements); found.found {
		t.Fatalf("on a page without one: %+v", found)
	}
	withCaptcha(fake)
	found := captchaIn(fake.elements)
	if !found.found || found.box.ID != robotBox || found.audio == nil || found.audio.ID != 8 {
		t.Fatalf("found %+v", found)
	}
	if found.area != (mac.Rect{X: 100, Y: 400, W: 260, H: 54}) {
		t.Errorf("area %+v", found.area)
	}
	if found.passed(fake.elements, true) {
		t.Error("passed before anyone did it")
	}
	ticked := append([]Element(nil), fake.elements...)
	ticked[robotBox-1].Value = "1"
	if !found.passed(ticked, false) || !found.passed(fake.elements[:5], true) {
		t.Error("not passed once ticked, or once gone")
	}
	if found.passed(fake.elements[:5], false) || found.passed(nil, false) {
		t.Error("passed because the list was cut short")
	}
	for _, text := range []string{"Verify you are human", "hCaptcha", "Are you a robot?"} {
		if !captchaIn([]Element{{ID: 1, Role: roleText, Label: text}}).found {
			t.Errorf("missed %q", text)
		}
	}
	if captchaIn([]Element{{ID: 1, Role: "AXButton", Label: "Robot vacuum cleaners"}}).found {
		t.Error("a page about robots")
	}
}

// handover runs steps in the background, as the model would, and returns what
// they come to.
func handover(t *testing.T, d *Desktop, steps string) <-chan [2]string {
	t.Helper()
	done := make(chan [2]string, 1)
	go func() {
		parsed, err := parseSteps(steps)
		if err != nil {
			done <- [2]string{err.Error(), "false"}
			return
		}
		result, err := d.Act(parsed, false, 0)
		if err != nil {
			done <- [2]string{err.Error(), "false"}
			return
		}
		ok := "true"
		if result.IsError {
			ok = "false"
		}
		done <- [2]string{result.Text, ok}
	}()
	return done
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !condition(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

// TestCaptchaHandoff shows the person the CAPTCHA, tells them, and goes on by
// itself once they've ticked it, without touching it.
func TestCaptchaHandoff(t *testing.T) {
	fake := newFake()
	withCaptcha(fake)
	d := bench(t, fake, Options{Images: true})
	var told []string
	var mu sync.Mutex
	d.Tell = func(text string) { mu.Lock(); told = append(told, text); mu.Unlock() }
	if result, _ := d.See(false, 0); !strings.Contains(result.Text, "A CAPTCHA is on the screen ([6])") {
		t.Fatalf("the model wasn't told: %s", result.Text)
	}

	done := handover(t, d, `[{"do":"handoff"},{"do":"click","id":1}]`)
	waitFor(t, "waiting for the person", func() bool { doing, _, _ := d.session.Now(); return doing == session.Handing })
	fake.mu.Lock()
	notes, marks := fake.notes, fake.marks[len(fake.marks)-1]
	fake.mu.Unlock()
	if len(marks) != 1 || marks[0].Label != "Please complete this CAPTCHA" || marks[0].Area.X != 100 {
		t.Errorf("not shown: %+v", marks)
	}
	if len(notes) != 1 || !strings.Contains(notes[0].Label, "show grid") || !strings.Contains(notes[0].Label, "Get an audio challenge") ||
		!strings.Contains(notes[0].Label, "click I'm not a robot") {
		t.Errorf("no help for someone without a mouse: %+v", notes)
	}
	mu.Lock()
	if len(told) != 1 || !strings.Contains(told[0], "only you can do") {
		t.Errorf("told %q", told)
	}
	mu.Unlock()

	fake.change(func() { fake.elements[robotBox-1].Value = "1" }) // the person ticks it
	got := <-done
	if got[1] != "false" || !strings.Contains(got[0], "completed the CAPTCHA") || !strings.Contains(got[0], "STOPPED") {
		t.Errorf("after it was done: %s", got[0])
	}
	if len(fake.did("click")) != 0 || len(fake.did("key")) != 0 {
		t.Errorf("touched it: %q", fake.did(""))
	}
	if doing, _, _ := d.session.Now(); doing == session.Handing || len(fake.notes) != 0 {
		t.Error("still waiting for the person")
	}
}

// TestCaptchaNeverTouched hands the CAPTCHA over when the model goes for it, by
// click or by keyboard, instead of doing it.
func TestCaptchaNeverTouched(t *testing.T) {
	for _, steps := range []string{
		`[{"do":"click","id":6}]`,
		`[{"do":"click","at":[310,440]}]`,
		`[{"do":"key","keys":"space"}]`,
		`[{"do":"type","text":"wrbt4"}]`,
	} {
		fake := newFake()
		withCaptcha(fake)
		fake.focused.Info.Label, fake.focused.Info.Frame = "Enter what you hear", mac.Rect{X: 120, Y: 405, W: 100, H: 20}
		d := bench(t, fake, Options{Images: true})
		done := handover(t, d, steps)
		waitFor(t, "waiting for the person", func() bool { doing, _, _ := d.session.Now(); return doing == session.Handing })
		fake.change(func() { fake.elements = fake.elements[:5] }) // done, and gone
		got := <-done
		if got[1] != "true" || !strings.Contains(got[0], "only the user may do") {
			t.Errorf("%s: %s", steps, got[0])
		}
		if len(fake.did("click")) != 0 || len(fake.did("key")) != 0 || len(fake.did("type")) != 0 {
			t.Errorf("%s: touched it: %q", steps, fake.did(""))
		}
	}
	// Elsewhere on the page, it isn't in the way.
	fake := newFake()
	withCaptcha(fake)
	fake.focused.Info.Frame = mac.Rect{X: 600, Y: 600, W: 100, H: 20}
	d := bench(t, fake, Options{Images: true})
	if text, ok := act(t, d, `[{"do":"click","id":1},{"do":"type","text":"hi"}]`); !ok || len(fake.did("click")) != 1 {
		t.Errorf("held up by a CAPTCHA elsewhere: %s", text)
	}
}

// TestCaptchaWaitEnds lets the person stop, speak up, or not get round to it.
func TestCaptchaWaitEnds(t *testing.T) {
	fake := newFake()
	withCaptcha(fake)
	d := bench(t, fake, Options{Images: true})
	d.session.Add("work")
	d.session.Next()

	done := handover(t, d, `[{"do":"handoff"}]`)
	waitFor(t, "waiting", func() bool { doing, _, _ := d.session.Now(); return doing == session.Handing })
	d.session.Say("I can't use a mouse")
	if got := <-done; !strings.Contains(got[0], "Voice Control") {
		t.Errorf("after they spoke: %s", got[0])
	}
	d.session.Notes()

	done = handover(t, d, `[{"do":"voice_control"},{"do":"click","id":1}]`)
	if got := <-done; got[1] != "true" || len(fake.did("open Voice Control settings")) != 1 {
		t.Errorf("voice control: %s", got[0])
	}

	before := handoffTime
	handoffTime = 300 * time.Millisecond
	defer func() { handoffTime = before }()
	if got := <-handover(t, d, `[{"do":"handoff"}]`); got[1] != "false" || !strings.Contains(got[0], "wasn't completed") {
		t.Errorf("when it took too long: %s", got[0])
	}

	done = handover(t, d, `[{"do":"handoff"}]`)
	waitFor(t, "waiting", func() bool { doing, _, _ := d.session.Now(); return doing == session.Handing })
	d.session.Stop()
	if got := <-done; got[1] != "false" || !strings.Contains(got[0], "stopped") {
		t.Errorf("after a stop: %s", got[0])
	}
}

// TestCaptchaMidBatch has an earlier step bring up a CAPTCHA the model hasn't seen.
func TestCaptchaMidBatch(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{Images: true})
	var once sync.Once
	fake.onDo = func(what string) {
		if strings.HasPrefix(what, "release") {
			once.Do(func() {
				fake.change(func() {
					withCaptcha(fake)
					fake.focused.Info.Frame = mac.Rect{X: 120, Y: 405, W: 100, H: 20}
				})
			})
		}
	}
	done := handover(t, d, `[{"do":"click","id":1},{"do":"type","text":"hi"}]`)
	waitFor(t, "waiting for the person", func() bool { doing, _, _ := d.session.Now(); return doing == session.Handing })
	fake.change(func() { fake.elements = fake.elements[:5] })
	if got := <-done; !strings.Contains(got[0], "only the user may do") || len(fake.did("type")) != 0 {
		t.Errorf("typed into it: %s %q", got[0], fake.did(""))
	}
}

// TestCaptchaIncompleteRead keeps waiting while what's on the screen can't be read
// in full, unless the CAPTCHA itself is known to be gone.
func TestCaptchaIncompleteRead(t *testing.T) {
	fake := newFake()
	withCaptcha(fake)
	d := bench(t, fake, Options{Images: true})
	all := fake.elements
	done := handover(t, d, `[{"do":"handoff"}]`)
	waitFor(t, "waiting", func() bool { doing, _, _ := d.session.Now(); return doing == session.Handing })
	still := func(what string) {
		t.Helper()
		select {
		case got := <-done:
			t.Fatalf("%s ended it: %s", what, got[0])
		case <-time.After(time.Second):
		}
	}
	fake.change(func() { fake.unread = func() ([]Element, bool) { return nil, false } })
	still("an app that doesn't answer")
	fake.change(func() { fake.unread = func() ([]Element, bool) { return all[:5], true } })
	still("a list cut short")
	fake.change(func() { fake.elements = all[:5] }) // still cut short, but the box is gone
	if got := <-done; got[1] != "true" {
		t.Errorf("once gone from a long page: %s", got[0])
	}
}
