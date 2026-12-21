//go:build darwin

package desktop

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/fixture"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/session"
)

// The live tests use this Mac's real screen, mouse and keyboard on a small app of
// their own. They need both permissions and about a minute of hands off, so they
// only run when asked for:
//
//	TOOLAZY_LIVE=1 go test -run Live -v ./src/internal/desktop
func liveTests() bool { return os.Getenv("TOOLAZY_LIVE") == "1" }

const (
	fixtureVariable = "TOOLAZY_FIXTURE"
	fixtureDisplay  = "TOOLAZY_FIXTURE_DISPLAY"
)

// liveHost is this Mac, except that it answers approvals the way a test says.
type liveHost struct {
	MacHost
	answer mac.Answer
	asked  []string
}

func (h *liveHost) Approve(title, detail, _ string, _ func() bool) mac.Answer {
	h.asked = append(h.asked, title+"\n"+detail)
	return h.answer
}

// liveBench starts the fixture app, and limits the engine to it.
func liveBench(t *testing.T, kind string, display int) (*Desktop, *liveHost, <-chan string) {
	t.Helper()
	if !liveTests() {
		t.Skip("set TOOLAZY_LIVE=1 to let this use the real screen, mouse and keyboard")
	}
	if !mac.CanUseAccessibility() || !mac.CanRecordScreen() {
		t.Fatal("macOS hasn't granted both permissions to the app that runs the tests; see `toolazy doctor`")
	}
	app := exec.Command(os.Args[0])
	app.Env = append(os.Environ(), fixtureVariable+"="+kind, fmt.Sprintf("%s=%d", fixtureDisplay, display))
	out, err := app.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 1000)
	go func() {
		defer close(events)
		for lines := bufio.NewScanner(out); lines.Scan(); {
			events <- lines.Text()
		}
	}()
	t.Cleanup(func() {
		app.Process.Kill()
		for range events {
		}
		app.Wait()
	})
	expect(t, events, "ready")
	for deadline := time.Now().Add(5 * time.Second); ; pause(20) {
		if front, _ := mac.FrontApp(); front.PID == app.Process.Pid {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the fixture didn't come to the front")
		}
	}
	found, _ := mac.AppByPID(app.Process.Pid)
	host := &liveHost{}
	desktop := New(Options{Apps: []string{found.Name}, Images: true, Display: display}, host, session.New(nil))
	if _, err := desktop.See(true, 0); err != nil {
		t.Fatal(err)
	}
	return desktop, host, events
}

// expect waits for something to really happen in the fixture.
func expect(t *testing.T, events <-chan string, want string) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case got, ok := <-events:
			if !ok {
				t.Fatalf("the fixture ended before %q", want)
			}
			if got == want {
				return
			}
		case <-timeout:
			t.Fatalf("%q never happened", want)
		}
	}
}

// quiet fails if something happened that shouldn't have.
func quiet(t *testing.T, events <-chan string, unwanted string) {
	t.Helper()
	pause(300)
	for {
		select {
		case got := <-events:
			if got == unwanted {
				t.Errorf("%q happened", unwanted)
			}
		default:
			return
		}
	}
}

func clickOn(t *testing.T, desktop *Desktop, label string) string {
	t.Helper()
	for id, element := range desktop.last.elements {
		if element.Label == label {
			return fmt.Sprintf(`{"do":"click","id":%d}`, id)
		}
	}
	t.Fatalf("%q isn't listed: %v", label, desktop.last.elements)
	return ""
}

func TestLiveTypingAndApproval(t *testing.T) {
	desktop, host, events := liveBench(t, "form", 1)
	text, ok := act(t, desktop, `[{"do":"type","text":"Ann"}]`)
	if !ok {
		t.Fatal(text)
	}
	has(t, text, "the field shows them")
	expect(t, events, "text Ann")

	if _, ok := act(t, desktop, "["+clickOn(t, desktop, "Delete")+"]"); ok || len(host.asked) != 1 {
		t.Errorf("asked %q", host.asked)
	}
	quiet(t, events, "deleted")
	host.answer = mac.Allowed
	if text, ok := act(t, desktop, "["+clickOn(t, desktop, "Delete")+"]"); !ok {
		t.Error(text)
	}
	expect(t, events, "deleted")
}

func TestLiveDialog(t *testing.T) {
	desktop, host, events := liveBench(t, "form", 1)
	text, ok := act(t, desktop, "["+clickOn(t, desktop, "Ask")+`,{"do":"type","text":"lost"}]`)
	if ok {
		t.Errorf("typed into a dialog: %s", text)
	}
	has(t, text, "A dialog appeared", "delete the fixture")
	expect(t, events, "asked")
	if _, ok := act(t, desktop, "["+clickOn(t, desktop, "OK")+"]"); ok || len(host.asked) != 1 {
		t.Errorf("agreed without asking: %q", host.asked)
	}
	if text, ok := act(t, desktop, "["+clickOn(t, desktop, "Cancel")+"]"); !ok {
		t.Error(text)
	}
	expect(t, events, "cancelled")
}

func TestLiveTakeover(t *testing.T) {
	desktop, _, _ := liveBench(t, "form", 1)
	go func() {
		pause(700)
		fixture.Nudge()
	}()
	began := time.Now()
	text, ok := act(t, desktop, `[{"do":"wait","seconds":10,"text":"never shown"}]`)
	if ok || time.Since(began) > 5*time.Second {
		t.Errorf("didn't notice the person after %v: %s", time.Since(began), text)
	}
	has(t, text, "took over")
}

func testLiveCanvas(t *testing.T, display int) {
	desktop, host, events := liveBench(t, "canvas", display)
	frame := desktop.last.focus.Frame
	// The middle of the green box, up from the bottom because of the title bar.
	at := desktop.toModel(mac.Point{X: frame.X + 200, Y: frame.Y + frame.H - 130})
	step := fmt.Sprintf(`[{"do":"click","x":%v,"y":%v}]`, at.X, at.Y)
	if _, ok := act(t, desktop, step); ok || len(host.asked) != 1 {
		t.Errorf("clicked in an app that says nothing without asking: %q", host.asked)
	}
	host.answer = mac.Allowed
	if text, ok := act(t, desktop, step); !ok {
		t.Error(text)
	}
	expect(t, events, "canvas hit")
}

func TestLiveCanvas(t *testing.T) { testLiveCanvas(t, 1) }

func TestLiveSecondDisplay(t *testing.T) {
	if liveTests() && len(mac.Displays()) < 2 {
		t.Skip("this Mac has one display")
	}
	testLiveCanvas(t, 2)
}

func TestLiveApprovalTimesOut(t *testing.T) {
	if !liveTests() {
		t.Skip("set TOOLAZY_LIVE=1 to let this show a prompt")
	}
	if got := mac.Approve("Live test", "Leave this alone.", "", time.Second, func() bool { return false }); got != mac.Declined {
		t.Errorf("no answer counted as %v", got)
	}
}

// TestLiveSuccessAndLatency repeats a short task and reports how often it really
// worked and how long the engine took.
func TestLiveSuccessAndLatency(t *testing.T) {
	desktop, _, events := liveBench(t, "form", 1)
	const rounds = 20
	var took []time.Duration
	worked := 0
	for range rounds {
		steps := "[" + clickOn(t, desktop, "Plain") + "]"
		began := time.Now()
		text, ok := act(t, desktop, steps)
		took = append(took, time.Since(began))
		if !ok {
			t.Log(strings.TrimSpace(text))
			continue
		}
		expect(t, events, "plain")
		worked++
	}
	slices.Sort(took)
	t.Logf("%d of %d worked; a click and a new look took %v (median), %v (slowest)", worked, rounds, took[rounds/2], took[rounds-1])
	if worked != rounds {
		t.Errorf("only %d of %d worked", worked, rounds)
	}
}
