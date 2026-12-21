//go:build darwin

package mac

// Ref is a Core Foundation object: an accessibility element, or an array of
// them. Zero means there is none, and every method accepts that. Unless a
// function says its result is borrowed, the caller owns it and must Release it.
type Ref uintptr

func (r Ref) c() uintptr { return uintptr(r) }

func (r Ref) Retain() Ref { return Ref(nativeCfRetain(r.c())) }
func (r Ref) Release()    { nativeCfRelease(r.c()) }

// Len is the number of items in an array, or 0 for anything else.
func (r Ref) Len() int { return int(nativeCfCount(r.c())) }

// At returns an item of an array. It is borrowed: valid while the array is.
func (r Ref) At(index int) Ref { return Ref(nativeCfAt(r.c(), int32(index))) }

// Hash and Same identify an element: two reads of one button give different
// refs that are the Same.
func (r Ref) Hash() uintptr       { return uintptr(nativeCfHash(r.c())) }
func (r Ref) Same(other Ref) bool { return nativeCfSame(r.c(), other.c()) != 0 }

// ValueMax is the longest value Info reads, in bytes. Longer ones are cut off.
const ValueMax = TL_VALUE_MAX

// SetTimeout limits how long any app may take to answer, so a hung one can't
// hang us.
func SetTimeout(seconds float64) { nativeAxSetTimeout(float32(seconds)) }

// AppElement is the root of an app's interface.
func AppElement(pid int) Ref { return Ref(nativeAxApp(int32(pid))) }

// HitTest finds the element at a point on the screen.
func HitTest(p Point) Ref { return Ref(nativeAxHitTest(float64(p.X), float64(p.Y))) }

func (r Ref) FocusedWindow() Ref  { return Ref(nativeAxFocusedWindow(r.c())) }
func (r Ref) Windows() Ref        { return Ref(nativeAxWindows(r.c())) }
func (r Ref) FocusedElement() Ref { return Ref(nativeAxFocusedElement(r.c())) }
func (r Ref) DefaultButton() Ref  { return Ref(nativeAxDefaultButton(r.c())) }

// Dialog is what has to be answered before the window can be used, if anything.
func (r Ref) Dialog() Ref { return Ref(nativeAxDialog(r.c())) }

func (r Ref) Parent() Ref { return Ref(nativeAxParent(r.c())) }

func (r Ref) Children() Ref { return Ref(nativeAxChildren(r.c())) }

// EnableManualAccessibility asks Chromium and Electron apps, which otherwise
// expose nothing, to describe their interface.
func (r Ref) EnableManualAccessibility() { nativeAxEnableManualAccessibility(r.c()) }

// Caret returns the lower edge of the insertion point when available.
func (r Ref) Caret() (Point, bool) {
	var x, y float64
	ok := nativeCaret(r.c(), &x, &y) != 0
	return Point{X: float64(x), Y: float64(y)}, ok
}

// PID is the process an element belongs to, or 0 if unknown.
func (r Ref) PID() int { return int(nativeAxPid(r.c())) }

// Frame asks where an element is now. False if it's gone.
func (r Ref) Frame() (Rect, bool) {
	var x, y, w, h float64
	if nativeAxFrame(r.c(), &x, &y, &w, &h) == 0 {
		return Rect{}, false
	}
	return Rect{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}, true
}

// Control is something that acts when it's clicked.
type Control struct {
	Found bool
	Role  string
	Label string
	Hints string // help text and identifiers, which nobody sees on the screen
}

// Control is the control at or above an element: clicks often land on the text or
// icon inside a button. Not found when there is none, because clicking plain text
// triggers nothing.
func (r Ref) Control() Control {
	var raw nativeControl
	nativeAxControl(r.c(), &raw)
	return Control{raw.found != 0, fromHost(&raw.role[0]), fromHost(&raw.label[0]), fromHost(&raw.hints[0])}
}

// Related reports whether either element is inside the other.
func (r Ref) Related(other Ref) bool { return nativeAxRelated(r.c(), other.c()) != 0 }

// InWeb reports whether an element is part of a web page.
func (r Ref) InWeb() bool { return nativeAxInWeb(r.c()) != 0 }

// Info is what an element says about itself.
type Info struct {
	Role     string
	Subrole  string
	Label    string
	Value    string // "(hidden)" for passwords
	Frame    Rect   // zero if it has none
	Enabled  bool
	Focused  bool
	Selected bool
	Secure   bool // a password field
}

func infoFrom(raw *nativeElement) Info {
	return Info{
		Role:     fromHost(&raw.role[0]),
		Subrole:  fromHost(&raw.subrole[0]),
		Label:    fromHost(&raw.label[0]),
		Value:    fromHost(&raw.value[0]),
		Frame:    Rect{X: float64(raw.x), Y: float64(raw.y), W: float64(raw.w), H: float64(raw.h)},
		Enabled:  raw.enabled != 0,
		Focused:  raw.focused != 0,
		Selected: raw.selected != 0,
		Secure:   raw.secure != 0,
	}
}

// Info reads an element in one round trip to its app.
func (r Ref) Info() Info {
	var raw nativeElement
	nativeAxRead(r.c(), &raw, nil)
	return infoFrom(&raw)
}

// InfoAndChildren also returns an array of what's inside: only the visible rows
// for a table. The caller must Release it.
func (r Ref) InfoAndChildren() (Info, Ref) {
	var raw nativeElement
	var children uintptr
	nativeAxRead(r.c(), &raw, &children)
	return infoFrom(&raw), Ref(children)
}
