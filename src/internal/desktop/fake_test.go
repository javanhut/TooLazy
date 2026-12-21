//go:build darwin

package desktop

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/session"
)

// fakeMac is a simulated Mac: one app in front with a few controls, whose screen
// is a plain picture. Tests change it, or hook into what happens to it.
type fakeMac struct {
	mu sync.Mutex

	ink  []inked // every call to the lasting drawing
	nibs int     // times the pen's tip moved

	displays []mac.Display
	started  mac.Display // what is being captured
	placed   mac.Rect
	frame    *image.RGBA
	changed  time.Time

	front    mac.App
	apps     map[int]mac.App
	elements []Element
	unread   func() ([]Element, bool) // what Read gives instead, if not nil
	gone     map[int]bool
	now      map[int]mac.Info // elements that changed since they were listed
	focused  focus
	hit      func(point mac.Point, id int) under

	blind     bool // without Screen Recording
	askedSee  int
	unwatched bool
	stopped   bool
	tookOver  bool

	// done is everything that was done to the Mac.
	done   []string
	held   bool
	onDo   func(what string)
	onType func(text string) string // what the field makes of typed text

	asked  []string
	always []string
	answer func() mac.Answer

	paw   []string // what the person was shown of the pointer
	marks [][]mac.Mark
	notes []mac.Mark
	let   int // tracked elements let go of
}

var (
	editor   = mac.App{PID: 100, Name: "Editor", Bundle: "com.example.editor"}
	other    = mac.App{PID: 200, Name: "Other", Bundle: "com.example.other"}
	terminal = mac.App{PID: 300, Name: "Terminal", Bundle: "com.apple.Terminal"}
)

func newFake() *fakeMac {
	field := mac.Info{Role: "AXTextField", Label: "Name", Frame: mac.Rect{X: 100, Y: 200, W: 200, H: 20}, Enabled: true, Focused: true}
	fake := &fakeMac{
		displays: []mac.Display{{ID: 1, Bounds: mac.Rect{W: 1000, H: 800}, Scale: 2, Main: true}},
		changed:  time.Now(), front: editor, gone: map[int]bool{}, now: map[int]mac.Info{},
		apps:    map[int]mac.App{editor.PID: editor, other.PID: other, terminal.PID: terminal},
		focused: focus{Window: 1, Title: "Untitled", Frame: mac.Rect{W: 900, H: 700}, Known: true, Element: 10, Info: field},
	}
	for index, label := range []string{"Open", "Send", "", "Sidebar", "Zoom"} {
		info := mac.Info{Role: "AXButton", Label: label, Frame: mac.Rect{X: 100 * float64(index+1), Y: 100, W: 60, H: 20}, Enabled: true}
		fake.elements = append(fake.elements, newElement(index+1, info, info.Frame))
	}
	return fake
}

const (
	openButton = iota + 1
	sendButton
	blankButton
)

func (f *fakeMac) do(format string, args ...any) {
	f.mu.Lock()
	what := fmt.Sprintf(format, args...)
	f.done, f.changed = append(f.done, what), time.Now()
	f.mu.Unlock()
	if f.onDo != nil {
		f.onDo(what)
	}
}

// did is everything done of one kind, such as "click".
func (f *fakeMac) did(kind string) (found []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, what := range f.done {
		if strings.HasPrefix(what, kind) {
			found = append(found, what)
		}
	}
	return found
}

// paint fills part of the screen with a color.
func (f *fakeMac) paint(area image.Rectangle, shade color.RGBA) {
	next := image.NewRGBA(f.frame.Rect)
	copy(next.Pix, f.frame.Pix)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			next.SetRGBA(x, y, shade)
		}
	}
	f.frame = next
}

func (f *fakeMac) Permitted() bool { return true }

func (f *fakeMac) CanSee() bool { return !f.blind }

func (f *fakeMac) AskToSee() { f.askedSee++ }

func (f *fakeMac) Watch() bool { return !f.unwatched }

func (f *fakeMac) Displays() []mac.Display { return f.displays }

func (f *fakeMac) RefreshScreen(mac.Apps) error { return nil }

func (f *fakeMac) StopScreen() { f.started, f.frame = mac.Display{}, nil }

func (f *fakeMac) StartScreen(display mac.Display, _ mac.Apps, width, height int) error {
	if f.started != display {
		f.started, f.frame = display, image.NewRGBA(image.Rect(0, 0, width, height))
	}
	return nil
}

func (f *fakeMac) Frame(width, height int) *image.RGBA {
	if f.frame == nil || f.frame.Rect.Dx() != width || f.frame.Rect.Dy() != height {
		return nil
	}
	return f.frame
}

func (f *fakeMac) LastChange() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changed
}

func (f *fakeMac) FrontApp() (mac.App, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.front, f.front.PID != 0
}

func (f *fakeMac) AppByPID(pid int) (mac.App, bool) { app, ok := f.apps[pid]; return app, ok }

func (f *fakeMac) RunningApp(name string) (mac.App, bool) {
	for _, app := range f.apps {
		if strings.EqualFold(app.Name, name) {
			app.Path = "/" + app.Name
			return app, true
		}
	}
	return mac.App{}, false
}

func (f *fakeMac) FindApp(string) (string, bool) { return "", false }

func (f *fakeMac) OpenApp(path string) (mac.App, error) {
	app, _ := f.RunningApp(path[1:])
	f.setFront(app)
	f.do("open %s", app.Name)
	return app, nil
}

func (f *fakeMac) setFront(app mac.App) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.front = app
}

func (f *fakeMac) PIDs(names []string) (pids []int) {
	for _, name := range names {
		if app, ok := f.RunningApp(name); ok {
			pids = append(pids, app.PID)
		}
	}
	return pids
}

func (f *fakeMac) OpenVoiceControl() { f.do("open Voice Control settings") }

// inked is one call to the lasting drawing.
type inked struct {
	ink   mac.Ink
	clip  mac.Rect
	clear bool
}

// DrawInk touches what a real pen would: the stroke's bounds and half its width,
// or roughly the words.
func (f *fakeMac) DrawInk(ink mac.Ink, clip mac.Rect) mac.Rect {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ink = append(f.ink, inked{ink: ink, clip: clip})
	var area mac.Rect
	switch {
	case ink.Kind == mac.InkText:
		area = mac.Rect{X: ink.Area.X, Y: ink.Area.Y, W: ink.Size * 0.6 * float64(len(ink.Text)), H: ink.Size * 1.3}
	case len(ink.Points) > 0:
		area = mac.Rect{X: ink.Points[0].X, Y: ink.Points[0].Y}
		for _, point := range ink.Points[1:] {
			area = union(area, mac.Rect{X: point.X, Y: point.Y}, true)
		}
		pad := ink.Width/2 + 1
		area = mac.Rect{X: area.X - pad, Y: area.Y - pad, W: area.W + 2*pad, H: area.H + 2*pad}
	default:
		area = ink.Area
	}
	if !clip.Empty() {
		left, top := max(area.X, clip.X), max(area.Y, clip.Y)
		right, bottom := min(area.X+area.W, clip.X+clip.W), min(area.Y+area.H, clip.Y+clip.H)
		area = mac.Rect{X: left, Y: top, W: max(right-left, 0), H: max(bottom-top, 0)}
	}
	return area
}

func (f *fakeMac) ClearInk(area mac.Rect) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ink = append(f.ink, inked{clip: area, clear: true})
}

func (f *fakeMac) ShowNib(visible bool, _ mac.Point, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if visible {
		f.nibs++
	}
}

func (f *fakeMac) OpenApps() (apps []mac.App) {
	for _, app := range f.apps {
		apps = append(apps, app)
	}
	return apps
}

func (f *fakeMac) Read(int, mac.Rect) ([]Element, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.unread != nil {
		return f.unread()
	}
	return slices.Clone(f.elements), false
}

// change alters the simulated Mac while the engine may be looking at it.
func (f *fakeMac) change(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeMac) Live(id int) (live, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gone[id] || id < 1 || id > len(f.elements) {
		return live{}, false
	}
	element := f.elements[id-1]
	info := mac.Info{Role: element.Role, Label: element.Label, Frame: element.Frame, Enabled: true}
	if changed, ok := f.now[id]; ok {
		info = changed
	}
	return live{info, editor.PID}, true
}

type fakeSubject struct {
	on *fakeMac
	id int
}

func (s fakeSubject) Frame() (mac.Rect, bool) {
	now, ok := s.on.Live(s.id)
	return now.Info.Frame, ok
}

func (s fakeSubject) PID() int { return editor.PID }

func (s fakeSubject) Release() { s.on.let++ }

func (f *fakeMac) Track(id int) (tracked, bool) { return fakeSubject{f, id}, true }

func (f *fakeMac) Under(point mac.Point, id int) under {
	if f.hit != nil {
		return f.hit(point, id)
	}
	for number := range f.elements {
		if now, ok := f.Live(number + 1); ok && now.Info.Frame.Contains(point) {
			return under{true, editor.PID, mac.Control{Found: true, Role: now.Info.Role, Label: now.Info.Label}, id == 0 || id == number+1}
		}
	}
	return under{Found: true, PID: editor.PID, Related: true}
}

func (f *fakeMac) Focus(int) focus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.focused
}

func (f *fakeMac) MoveMouse(point mac.Point) { f.do("move %v", point) }

func (f *fakeMac) Point(point mac.Point, clicks bool) {
	what := "at"
	if clicks {
		what = "clicks"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	last := "reading"
	if len(f.done) > 0 {
		last = f.done[len(f.done)-1]
	}
	f.paw = append(f.paw, fmt.Sprintf("%s %v after %s", what, point, last))
}

func (f *fakeMac) MouseDown(point mac.Point, right bool, _ int) {
	f.held = true
	f.do("click %v", point)
}

func (f *fakeMac) MouseUp(point mac.Point, _ bool, _ int) { f.held = false; f.do("release %v", point) }

func (f *fakeMac) DragMouse(point mac.Point) { f.do("drag %v", point) }

func (f *fakeMac) Scroll(dx, dy float64) { f.do("scroll %v %v", dx, dy) }

func (f *fakeMac) Key(code uint16, _ uint64, down bool) {
	if down {
		f.do("key %d", code)
	}
}

func (*fakeMac) InsertText(int, uintptr, string) (bool, error) { return false, nil }

func (f *fakeMac) TypeCharacter(units []uint16) {
	text := string([]rune{rune(units[0])})
	if f.onType != nil {
		text = f.onType(text)
	}
	f.focused.Info.Value += text
	f.do("type %s", text)
}

func (f *fakeMac) ReleaseInputs() { f.held = false }

func (f *fakeMac) UserStopped() bool { return f.stopped }

func (f *fakeMac) UserTookOver(time.Time) bool { return f.tookOver }

func (f *fakeMac) UserIdle() time.Duration { return time.Hour }

func (f *fakeMac) ResumeUser() { f.stopped = false }

func (f *fakeMac) SetActive(bool) {}

func (f *fakeMac) Place(area mac.Rect) { f.placed = area }

func (f *fakeMac) Show(marks []mac.Mark) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.marks = append(f.marks, marks)
}

func (f *fakeMac) ShowNotes(notes []mac.Mark) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notes = notes
}

func (f *fakeMac) Approve(title, detail, always string, _ func() bool) mac.Answer {
	f.asked, f.always = append(f.asked, title+"\n"+detail), append(f.always, always)
	if f.answer == nil {
		return mac.Declined
	}
	return f.answer()
}

func allow() mac.Answer { return mac.Allowed }

// bench is a desktop on a simulated Mac that has been looked at once.
func bench(t *testing.T, fake *fakeMac, options Options) *Desktop {
	t.Helper()
	desktop := New(options, fake, session.New(nil))
	if _, err := desktop.See(false, 0); err != nil {
		t.Fatal(err)
	}
	return desktop
}

// act runs steps given as JSON and returns what the model is told.
func act(t *testing.T, desktop *Desktop, steps string) (text string, ok bool) {
	t.Helper()
	parsed, err := parseSteps(steps)
	if err != nil {
		t.Fatal(err)
	}
	result, err := desktop.Act(parsed, false, 0)
	if err != nil {
		return err.Error(), false
	}
	report, _, _ := strings.Cut(result.Text, "\n\n")
	return report, !result.IsError
}
