//go:build darwin

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/agent"
	"toolazy/src/internal/provider"
	"toolazy/src/internal/provider/providertest"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
)

// The simulated Mac changes at once, so there's no need for real patience.
func init() { patience = time.Second }

// taught is a desktop that keeps routines, on which a task was just done.
func taught(t *testing.T, fake *fakeMac, steps string) *Desktop {
	t.Helper()
	d := bench(t, fake, Options{})
	d.Routines = t.TempDir()
	if _, done, err := d.Quick("please set things up"); done || err != nil { // it's for the model
		t.Fatal(done, err)
	}
	if report, ok := act(t, d, steps); !ok {
		t.Fatal(report)
	}
	return d
}

// quick is what comes of saying something, and what that did to the Mac.
func quick(d *Desktop, fake *fakeMac, text string) (report, did string, done bool, err error) {
	before := len(fake.done)
	report, done, err = d.Quick(text)
	return report, strings.Join(fake.done[before:], "; "), done, err
}

const setUp = `[{"do":"click","id":1},{"do":"type","text":"hi"},{"do":"wait","seconds":0},{"do":"key","keys":"cmd+n"}]`

func TestRoutineIsDoneAgainByName(t *testing.T) {
	fake := newFake()
	d := taught(t, fake, setUp)
	if report, _, done, err := quick(d, fake, "Remember that as my Morning Setup."); !done || err != nil ||
		!strings.Contains(report, `click Button "Open", type "hi", press cmd+n`) {
		t.Fatal(report, done, err)
	}
	// Another day, with the button somewhere else and under another number.
	again := newFake()
	again.elements[0], again.elements[4] = again.elements[4], again.elements[0]
	again.elements[0].ID, again.elements[4].ID = 1, 5
	next := bench(t, again, Options{})
	next.Routines = d.Routines
	for _, said := range []string{"my morning setup", "Run my morning setup, please."} {
		report, did, done, err := quick(next, again, said)
		if !done || err != nil || !strings.Contains(did, "click {130 110}") || !strings.Contains(did, "type h; type i") || !strings.Contains(did, "key 45") {
			t.Errorf("%q: %q, %v, %v, did %s", said, report, done, err, did)
		}
	}
	if info, err := os.Stat(filepath.Join(d.Routines, routinesFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("file: %v, %v", info, err)
	}
	if report, _, _, _ := quick(next, again, "list my routines"); !strings.Contains(report, "morning setup") {
		t.Error(report)
	}
	if _, _, done, err := quick(next, again, "forget the routine my morning setup"); !done || err != nil {
		t.Error(done, err)
	}
	if _, did, done, _ := quick(next, again, "my morning setup"); done || did != "" {
		t.Error("ran a forgotten routine:", did)
	}
}

// TestRoutineStillAsks checks that a routine is no way around approvals, and that a
// model doesn't get to finish what the person turned down.
func TestRoutineStillAsks(t *testing.T) {
	fake := newFake()
	fake.answer = allow
	d := taught(t, fake, `[{"do":"click","id":2}]`)
	quick(d, fake, "remember that as send it off")
	asked := len(fake.asked)
	if _, did, done, err := quick(d, fake, "send it off"); !done || err != nil || len(fake.asked) != asked+1 || !strings.Contains(did, "click") {
		t.Error(did, done, err, fake.asked)
	}
	fake.answer = nil // declines
	if _, did, done, err := quick(d, fake, "send it off"); !done || err == nil || did != "" || strings.Contains(d.Situation(), "routine") {
		t.Error(did, done, err)
	}
}

func TestRoutineEndsWithThePerson(t *testing.T) {
	for name, end := range map[string]func(*fakeMac, *Desktop){
		"takeover": func(fake *fakeMac, _ *Desktop) { fake.tookOver = true },
		"stop":     func(_ *fakeMac, d *Desktop) { d.session.Abort() },
		"pause":    func(_ *fakeMac, d *Desktop) { d.session.Pause() },
	} {
		fake := newFake()
		d := taught(t, fake, setUp)
		quick(d, fake, "remember that as setup")
		fake.onDo = func(what string) {
			if strings.HasPrefix(what, "release") {
				end(fake, d)
			}
		}
		if _, did, done, err := quick(d, fake, "setup"); !done || err == nil || strings.Contains(did, "type") || d.leftover != "" {
			t.Errorf("%s: did %s, %v, %v, left %q", name, did, done, err, d.leftover)
		}
	}
}

func TestRoutineDoesNothingWhenTheScreenDiffers(t *testing.T) {
	if testing.Short() {
		t.Skip("each waits for the screen to be right")
	}
	for name, change := range map[string]func(*fakeMac){
		"another app":  func(f *fakeMac) { f.front = other },
		"gone":         func(f *fakeMac) { f.elements[0].Label = "Close" },
		"two of them":  func(f *fakeMac) { f.elements[3].Label = "Open" },
		"disabled":     func(f *fakeMac) { f.elements[0].Enabled = false },
		"dialog":       func(f *fakeMac) { f.focused.Dialog, f.focused.DialogText = 9, "Replace it?" },
		"other focus":  func(f *fakeMac) { f.focused.Info.Label = "Password hint" },
		"secret focus": func(f *fakeMac) { f.focused.Info.Secure = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake := newFake()
			steps, wrong := `[{"do":"click","id":1}]`, "click"
			if strings.HasSuffix(name, "focus") {
				steps, wrong = `[{"do":"type","text":"hi"}]`, "type"
			}
			d := taught(t, fake, steps)
			quick(d, fake, "remember that as setup")
			fake.change(func() { change(fake) })
			_, did, done, err := quick(d, fake, "setup")
			if done || err != nil || strings.Contains(did, wrong) {
				t.Errorf("did %s, %v, %v", did, done, err)
			}
			if now := d.Situation(); !strings.Contains(now, "Still to do: "+wrong) {
				t.Errorf("the model is told %q", now)
			}
			if strings.Contains(d.Situation(), "routine") {
				t.Error("the model is told twice")
			}
		})
	}
}

// TestRoutineWaitsForItsWindow checks that a step isn't done in the old window while
// the new one is still opening.
func TestRoutineWaitsForItsWindow(t *testing.T) {
	fake := newFake()
	d := bench(t, fake, Options{})
	d.Routines = t.TempDir()
	d.Quick("a new one please, with hi in it")
	act(t, d, `[{"do":"key","keys":"cmd+n"}]`)
	fake.change(func() { fake.focused.Window = 2 })
	d.See(false, 0)
	act(t, d, `[{"do":"type","text":"hi"}]`)
	quick(d, fake, "remember that as new one")
	looks := 0
	fake.unread = func() ([]Element, bool) {
		if len(fake.done) > 0 && strings.HasPrefix(fake.done[len(fake.done)-1], "key") {
			if looks++; looks == 3 {
				fake.focused.Window = 3
			}
		}
		return fake.elements, false
	}
	if _, did, done, err := quick(d, fake, "new one"); !done || err != nil || !strings.Contains(did, "type h") || looks < 3 {
		t.Errorf("did %s, %v, %v after %d looks", did, done, err, looks)
	}
}

func TestWhatIsNotRemembered(t *testing.T) {
	secret := newFake()
	secret.focused.Info.Secure = true
	secret.answer = allow
	twins := newFake()
	twins.elements[3].Label = "Open"
	for name, test := range map[string]struct {
		fake  *fakeMac
		steps string
	}{
		"password": {secret, `[{"do":"type","text":"hunter2"}]`},
		"position": {newFake(), `[{"do":"click","at":[600,500]}]`},
		"unnamed":  {newFake(), `[{"do":"right_click","id":3}]`},
		"twins":    {twins, `[{"do":"click","id":1}]`},
	} {
		test.fake.answer = allow
		d := taught(t, test.fake, test.steps)
		if len(d.trail.steps) != 0 {
			t.Errorf("%s: kept %v", name, d.trail.steps)
		}
		if report, _, done, err := quick(d, test.fake, "remember that as setup"); !done || err == nil {
			t.Errorf("%s: %q, %v", name, report, err)
		}
		if _, err := os.Stat(filepath.Join(d.Routines, routinesFile)); err == nil {
			t.Errorf("%s: wrote a file", name)
		}
	}
	d := taught(t, newFake(), `[{"do":"click","id":1}]`)
	if _, done, err := d.Quick("remember that as scroll down"); !done || err == nil {
		t.Error("took the name of a quick command")
	}
}

func TestBrokenRoutinesFileIsKept(t *testing.T) {
	fake := newFake()
	d := taught(t, fake, `[{"do":"click","id":1}]`)
	path := filepath.Join(d.Routines, routinesFile)
	os.WriteFile(path, []byte("{oops"), 0o600)
	if _, done, err := d.Quick("remember that as setup"); !done || err == nil {
		t.Error("no complaint")
	}
	if data, _ := os.ReadFile(path); string(data) != "{oops" {
		t.Errorf("overwrote it: %s", data)
	}
	if _, did, done, err := quick(d, fake, "click open"); !done || err != nil || !strings.Contains(did, "click") {
		t.Error("quick commands stopped working:", done, err)
	}
}

func TestPhoneCannotChangeRoutines(t *testing.T) {
	fake := newFake()
	d := taught(t, fake, `[{"do":"click","id":1}]`)
	d.Quick("remember that as setup")
	d.session.SayAway("from the phone")
	d.session.Next()
	for _, said := range []string{"remember that as setup", "forget the routine setup"} {
		if _, done, err := d.Quick(said); !done || err != errAtTheMac {
			t.Errorf("%s: %v, %v", said, done, err)
		}
	}
	if _, done, err := d.Quick("setup"); !done || err != nil {
		t.Error("can't run it either:", err)
	}
}

func TestRoutineCanEndInADialog(t *testing.T) {
	fake := newFake()
	dialog := func(id uintptr) { fake.change(func() { fake.focused.Dialog = id }) }
	fake.onDo = func(what string) {
		if strings.HasPrefix(what, "release") {
			dialog(9)
		}
	}
	d := taught(t, fake, `[{"do":"click","id":1}]`)
	quick(d, fake, "remember that as setup")
	dialog(0)
	if _, _, done, err := quick(d, fake, "setup"); !done || err != nil {
		t.Error(done, err)
	}
}

func TestDirectRunsRoutines(t *testing.T) {
	fake := newFake()
	d := taught(t, fake, `[{"do":"click","id":1}]`)
	d.Quick("remember that as setup")
	before := len(fake.did("click"))
	if _, done, err := d.Direct("setup"); !done || err != nil || len(fake.did("click")) != before+1 {
		t.Error(done, err)
	}
	fake.elements[0].Label = "Close"
	if _, done, err := d.Direct("setup"); !done || err == nil || !strings.Contains(err.Error(), "There's no Button") {
		t.Error(done, err)
	}
}

// TestModelFinishesARoutine goes from a routine that can't go on to the model's next
// request, and to a routine that's right again.
func TestModelFinishesARoutine(t *testing.T) {
	fake := newFake()
	d := taught(t, fake, `[{"do":"click","id":1},{"do":"click","id":5}]`)
	d.Quick("remember that as setup")
	fake.elements[4].Label, fake.elements[4].said = "Zoom Now", "Zoom Now"

	server := providertest.Script(t, "text/event-stream",
		providertest.StreamedCall("act", `{"steps":[{"do":"click","id":5}]}`), // refused: it hasn't looked
		providertest.StreamedCall("act", `{"steps":[{"do":"click","id":5}]}`), providertest.StreamedText("Done."))
	requests := 0
	worker := agent.New(provider.NewOpenAI(server.URL, "m", "", "", &requests), "m", &requests, 5, func(name string, arguments map[string]any) tool.Result {
		return CallTool(d, name, arguments)
	})
	var told string
	worker.Situation = func() string { told = d.Situation(); return told }
	tasks := session.New(nil)
	d.session = tasks
	tasks.Add("setup")
	tasks.Add("remember that as setup")
	tasks.Add("setup")
	tasks.Close()
	before := len(fake.did("click"))
	if err := agent.Work(worker, tasks, "", d.Quick, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(told, `don't repeat it: click Button "Open". Still to do: click Button "Zoom".`) {
		t.Errorf("the model was told %q", told)
	}
	if clicks := len(fake.did("click")) - before; clicks != 4 || requests != 3 {
		t.Errorf("%d clicks and %d requests", clicks, requests)
	}
}

// BenchmarkRoutine is four steps of a routine, by name. No model is involved.
func BenchmarkRoutine(b *testing.B) {
	d, fake := benchDesktop(b)
	d.Routines = b.TempDir()
	steps, _ := parseSteps(setUp)
	if _, err := d.Act(steps, false, 0); err != nil {
		b.Fatal(err)
	}
	if _, _, err := d.Quick("remember that as setup"); err != nil {
		b.Fatal(err)
	}
	for range b.N {
		fake.focused.Info.Value = ""
		if _, done, err := d.Quick("setup"); !done || err != nil {
			b.Fatal(done, err)
		}
	}
}
