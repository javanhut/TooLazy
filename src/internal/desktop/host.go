//go:build darwin

package desktop

import (
	"image"
	"strings"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
)

// host is everything the engine needs from the computer it controls. The real
// one is MacHost; tests use a simulated one, because safety rules have to be
// checked without permissions and without touching anybody's screen.
type host interface {
	// Permitted reports whether macOS lets us read the interface and act.
	Permitted() bool
	// CanSee reports whether macOS lets us take pictures of the screen too.
	CanSee() bool
	// AskToSee has macOS ask the person for that, and returns at once.
	AskToSee()
	// Watch makes sure the person can interrupt, and reports whether they can.
	Watch() bool

	Displays() []mac.Display
	StartScreen(display mac.Display, apps mac.Apps, width, height int) error
	RefreshScreen(apps mac.Apps) error
	// StopScreen ends the capture and forgets the last picture.
	StopScreen()
	Frame(width, height int) *image.RGBA
	LastChange() time.Time

	FrontApp() (mac.App, bool)
	AppByPID(pid int) (mac.App, bool)
	RunningApp(name string) (mac.App, bool)
	FindApp(name string) (string, bool)
	OpenApp(path string) (mac.App, error)
	PIDs(names []string) []int
	// OpenApps are the apps the person has open, with their PID and Name.
	OpenApps() []mac.App
	// OpenVoiceControl shows Voice Control's settings, for the person to turn on.
	OpenVoiceControl()
	// DrawInk paints on top of the lasting drawing, only inside clip unless it's
	// empty, and returns the area touched. ClearInk blanks an area, or all of it
	// if the area is empty. ShowNib moves the pen's tip, or hides it.
	DrawInk(ink mac.Ink, clip mac.Rect) mac.Rect
	ClearInk(area mac.Rect)
	ShowNib(visible bool, at mac.Point, color string)

	// Read lists an app's visible interface. The numbers stay valid until the next
	// Read. truncated means something was left out.
	Read(pid int, bounds mac.Rect) (elements []Element, truncated bool)
	// Live re-reads a numbered element. False if it's gone.
	Live(id int) (live, bool)
	// Track follows an element even after later Reads.
	Track(id int) (tracked, bool)
	// Under is what a click at a point would hit. id is the element it's meant
	// for, or 0.
	Under(point mac.Point, id int) under
	// Focus is where an app's keyboard input would go.
	Focus(pid int) focus

	MoveMouse(point mac.Point)
	// Point shows the person where the AI's pointer is, and that it clicks. It
	// never holds up the real one.
	Point(point mac.Point, clicks bool)
	MouseDown(point mac.Point, right bool, clicks int)
	MouseUp(point mac.Point, right bool, clicks int)
	DragMouse(point mac.Point)
	Scroll(dx, dy float64)
	Key(code uint16, modifiers uint64, down bool)
	InsertText(pid int, element uintptr, text string) (bool, error)
	TypeCharacter(units []uint16)
	// ReleaseInputs lets go of anything still held down.
	ReleaseInputs()

	UserStopped() bool
	UserTookOver(since time.Time) bool
	UserIdle() time.Duration
	ResumeUser()

	SetActive(active bool)
	Place(area mac.Rect)
	Show(marks []mac.Mark)
	ShowNotes(notes []mac.Mark)
	// Approve asks the person. always titles a third button, if not empty.
	Approve(title, detail, always string, cancelled func() bool) mac.Answer
}

// live is a numbered element as it is now.
type live struct {
	Info mac.Info
	PID  int
}

// under is what's at a point on the screen.
type under struct {
	Found   bool
	PID     int
	Control mac.Control
	// Related is whether it's the element that was meant, or part of it.
	Related bool
}

// focus is where keyboard input goes.
type focus struct {
	Window     uintptr // identifies the window, 0 if there is none
	Title      string
	Frame      mac.Rect // the window's, zero if unknown
	Dialog     uintptr  // identifies the dialog waiting for an answer, 0 if there is none
	DialogText string

	// Known is whether the app said what has the focus.
	Known   bool
	Element uintptr
	Info    mac.Info
	Control mac.Control // what Space or Return would press
	Web     bool
	// Default is the button Return presses.
	Default mac.Control
}

// tracked is an element held on to for longer than one look at the screen.
type tracked interface {
	Frame() (mac.Rect, bool)
	PID() int
	Release()
}

// MacHost is this Mac.
type MacHost struct{ reader elementReader }

func (*MacHost) Permitted() bool { return mac.CanUseAccessibility() }

func (*MacHost) CanSee() bool { return mac.CanRecordScreen() }

func (*MacHost) AskToSee() {
	notice.Logf("The AI needs a picture of the screen for this. macOS asks you about Screen Recording; once it's on, run toolazy again.")
	mac.RequestScreenRecording()
}

func (*MacHost) Watch() bool {
	mac.SetTimeout(0.5)
	return mac.WatchUser() && mac.Watching()
}

func (*MacHost) Displays() []mac.Display { return mac.Displays() }

func (*MacHost) StartScreen(display mac.Display, apps mac.Apps, width, height int) error {
	return mac.StartScreen(display.ID, apps, width, height)
}

func (*MacHost) RefreshScreen(apps mac.Apps) error { return mac.RefreshScreen(apps) }

func (*MacHost) StopScreen() { mac.StopScreen() }

func (*MacHost) Frame(width, height int) *image.RGBA { return mac.Frame(width, height) }

func (*MacHost) LastChange() time.Time { return mac.LastChange() }

func (*MacHost) FrontApp() (mac.App, bool) { return mac.FrontApp() }

func (*MacHost) AppByPID(pid int) (mac.App, bool) { return mac.AppByPID(pid) }

func (*MacHost) RunningApp(name string) (mac.App, bool) { return mac.RunningApp(name) }

func (*MacHost) FindApp(name string) (string, bool) { return mac.FindApp(name) }

func (*MacHost) OpenApp(path string) (mac.App, error) { return mac.OpenApp(path) }

func (*MacHost) PIDs(names []string) []int { return mac.PIDs(names) }

func (*MacHost) OpenApps() []mac.App { return mac.OpenApps() }

func (*MacHost) OpenVoiceControl() { mac.OpenVoiceControlSettings() }

func (h *MacHost) Read(pid int, bounds mac.Rect) ([]Element, bool) {
	elements := h.reader.read(pid, bounds)
	return elements, h.reader.truncated
}

func (h *MacHost) Live(id int) (live, bool) {
	ref := h.reader.refs[id]
	if ref == 0 {
		return live{}, false
	}
	if _, ok := ref.Frame(); !ok || !h.reader.rows[id].valid(ref) {
		return live{}, false
	}
	return live{ref.Info(), ref.PID()}, true
}

type trackedRef struct {
	mac.Ref
	target rowTarget
}

func (t trackedRef) Frame() (mac.Rect, bool) {
	if !t.target.valid(t.Ref) {
		return mac.Rect{}, false
	}
	return t.Ref.Frame()
}

func (t trackedRef) Release() {
	if t.target.row != nil {
		t.target.row.root.Release()
	}
	t.Ref.Release()
}

func (h *MacHost) Track(id int) (tracked, bool) {
	ref := h.reader.refs[id]
	if ref == 0 {
		return nil, false
	}
	target := h.reader.rows[id]
	if target.row != nil {
		target.row.root.Retain()
	}
	return trackedRef{ref.Retain(), target}, true
}

func (h *MacHost) Under(point mac.Point, id int) under {
	mac.AvoidWidget(point) // or we'd be clicking ourselves
	hit := mac.HitTest(point)
	defer hit.Release()
	if hit == 0 {
		return under{}
	}
	return under{Found: true, PID: hit.PID(), Control: hit.Control(), Related: id == 0 || hit.Related(h.reader.refs[id])}
}

func (h *MacHost) Focus(pid int) focus {
	root := mac.AppElement(pid)
	defer root.Release()
	var at focus
	element := root.FocusedElement()
	if element != 0 {
		defer element.Release()
		at.Known, at.Element, at.Info = true, element.Hash(), element.Info()
		at.Control, at.Web = element.Control(), element.InWeb()
	}
	if window := root.FocusedWindow(); window != 0 {
		defer window.Release()
		info := window.Info()
		at.Window, at.Title, at.Frame = window.Hash(), phrase.OneLine(info.Label), info.Frame
		holder := window
		dialog := window.Dialog()
		if dialog == 0 && at.Web {
			dialog = focusedDialog(element)
		}
		if dialog == 0 && h.reader.webPID == pid && h.reader.webWindow == at.Window {
			if web := h.reader.refs[h.reader.webID]; web != 0 {
				dialog, _ = findPageDialog(web, at.Frame)
			}
		}
		if dialog != 0 {
			defer dialog.Release()
			at.Dialog, at.DialogText = dialog.Hash(), textInside(dialog)
			holder = dialog
		}
		button := holder.DefaultButton()
		at.Default = button.Control()
		button.Release()
	}
	return at
}

// textInside collects what a dialog says, leaving out its controls.
func textInside[T axTree[T]](dialog T) string {
	var parts []string
	budget := 80 // elements, so a huge sheet can't hold us up
	var visit func(ref T, depth int)
	visit = func(ref T, depth int) {
		if budget--; budget < 0 || depth > 12 {
			return
		}
		info, children := ref.InfoAndChildren()
		defer children.Release()
		if depth == 0 && pageDialog(info) {
			parts = append(parts, info.Label)
		}
		if info.Role == roleText {
			parts = append(parts, phrase.OrElse(info.Value, info.Label))
		}
		for index := range children.Len() {
			if budget <= 0 {
				break
			}
			visit(children.At(index), depth+1)
		}
	}
	visit(dialog, 0)
	return phrase.Clipped(phrase.OneLine(strings.Join(parts, " ")), 1000)
}

func (*MacHost) MoveMouse(point mac.Point) {
	mac.AvoidWidget(point)
	mac.MoveMouse(point)
}

func (*MacHost) Point(point mac.Point, clicks bool) {
	if clicks {
		mac.ClickCompanion(point)
		return
	}
	mac.MoveCompanion(point)
}

func (*MacHost) MouseDown(point mac.Point, right bool, clicks int) {
	mac.MouseDown(point, right, clicks)
}

func (*MacHost) MouseUp(point mac.Point, right bool, clicks int) { mac.MouseUp(point, right, clicks) }

func (*MacHost) DragMouse(point mac.Point) { mac.DragMouse(point) }

func (*MacHost) Scroll(dx, dy float64) { mac.Scroll(dx, dy) }

func (*MacHost) Key(code uint16, modifiers uint64, down bool) { mac.Key(code, modifiers, down) }

// Mark the caret without moving the physical mouse or changing focus.
func showField(field mac.Ref) {
	frame, ok := field.Frame()
	if !ok || frame.Empty() {
		return
	}
	point, ok := field.Caret()
	if !ok || !frame.Contains(point) {
		point = mac.Point{X: frame.X + min(10, frame.W/2), Y: frame.Y + min(18, frame.H/2)}
	}
	mac.MoveCompanion(point)
}

func (*MacHost) InsertText(pid int, element uintptr, text string) (bool, error) {
	root := mac.AppElement(pid)
	defer root.Release()
	field := root.FocusedElement()
	defer field.Release()
	if field == 0 || field.Hash() != element || field.Info().Secure {
		return false, notice.Errorf("The focused field changed before typing.")
	}
	showField(field)
	inserted, err := field.InsertText(text)
	if inserted {
		showField(field)
	}
	return inserted, err
}

func (*MacHost) TypeCharacter(units []uint16) { mac.TypeCharacter(units) }

func (*MacHost) ReleaseInputs() { mac.ReleaseInputs() }

func (*MacHost) UserStopped() bool { return mac.UserStopped() }

func (*MacHost) UserTookOver(since time.Time) bool {
	took := mac.UserTookOver(since)
	if took {
		mac.HideCompanion() // the pointer is theirs now
	}
	return took
}

func (*MacHost) UserIdle() time.Duration { return mac.UserIdle() }

func (*MacHost) ResumeUser() { mac.ResumeUser() }

func (*MacHost) SetActive(active bool) { mac.SetActive(active) }

func (*MacHost) Place(area mac.Rect) {
	mac.PlaceOverlay(area)
	mac.PlaceInk(area)
}

func (*MacHost) DrawInk(ink mac.Ink, clip mac.Rect) mac.Rect { return mac.DrawInk(ink, clip) }

func (*MacHost) ClearInk(area mac.Rect) { mac.ClearInk(area) }

func (*MacHost) ShowNib(visible bool, at mac.Point, color string) { mac.ShowNib(visible, at, color) }

func (*MacHost) Show(marks []mac.Mark) { mac.Show(marks) }

func (*MacHost) ShowNotes(notes []mac.Mark) { mac.ShowNotes(notes) }

func (*MacHost) Approve(title, detail, always string, cancelled func() bool) mac.Answer {
	return mac.Approve(title, detail, always, approvalTime, cancelled)
}

// approvalTime is how long the person has to answer. No answer means no.
const approvalTime = 45 * time.Second

func (*MacHost) InkError() error { return mac.InkError() }
