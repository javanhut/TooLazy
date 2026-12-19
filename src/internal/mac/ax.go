package mac

// #include "mac.h"
import "C"

// Ref is a Core Foundation object: an accessibility element, or an array of
// them. Zero means there is none, and every method accepts that. Unless a
// function says its result is borrowed, the caller owns it and must Release it.
type Ref uintptr

func (r Ref) c() C.CFTypeRef { return C.CFTypeRef(r) }

func (r Ref) Retain() Ref { return Ref(C.tl_cf_retain(r.c())) }
func (r Ref) Release()    { C.tl_cf_release(r.c()) }

// Len is the number of items in an array, or 0 for anything else.
func (r Ref) Len() int { return int(C.tl_cf_count(r.c())) }

// At returns an item of an array. It is borrowed: valid while the array is.
func (r Ref) At(index int) Ref { return Ref(C.tl_cf_at(r.c(), C.int(index))) }

// Hash and Same identify an element: two reads of one button give different
// refs that are the Same.
func (r Ref) Hash() uintptr       { return uintptr(C.tl_cf_hash(r.c())) }
func (r Ref) Same(other Ref) bool { return C.tl_cf_same(r.c(), other.c()) != 0 }

// ValueMax is the longest value Info reads, in bytes. Longer ones are cut off.
const ValueMax = C.TL_VALUE_MAX

// SetTimeout limits how long any app may take to answer, so a hung one can't
// hang us.
func SetTimeout(seconds float64) { C.tl_ax_set_timeout(C.float(seconds)) }

// AppElement is the root of an app's interface.
func AppElement(pid int) Ref { return Ref(C.tl_ax_app(C.int(pid))) }

// HitTest finds the element at a point on the screen.
func HitTest(p Point) Ref { return Ref(C.tl_ax_hit_test(C.double(p.X), C.double(p.Y))) }

func (r Ref) FocusedWindow() Ref  { return Ref(C.tl_ax_focused_window(r.c())) }
func (r Ref) Windows() Ref        { return Ref(C.tl_ax_windows(r.c())) }
func (r Ref) FocusedElement() Ref { return Ref(C.tl_ax_focused_element(r.c())) }
func (r Ref) DefaultButton() Ref  { return Ref(C.tl_ax_default_button(r.c())) }

// Dialog is what has to be answered before the window can be used, if anything.
func (r Ref) Dialog() Ref { return Ref(C.tl_ax_dialog(r.c())) }

func (r Ref) Parent() Ref { return Ref(C.tl_ax_parent(r.c())) }

func (r Ref) Children() Ref { return Ref(C.tl_ax_children(r.c())) }

// EnableManualAccessibility asks Chromium and Electron apps, which otherwise
// expose nothing, to describe their interface.
func (r Ref) EnableManualAccessibility() { C.tl_ax_enable_manual_accessibility(r.c()) }

// Caret returns the lower edge of the insertion point when available.
func (r Ref) Caret() (Point, bool) {
	var x, y C.double
	ok := C.tl_caret(r.c(), &x, &y) != 0
	return Point{float64(x), float64(y)}, ok
}

// PID is the process an element belongs to, or 0 if unknown.
func (r Ref) PID() int { return int(C.tl_ax_pid(r.c())) }

// Frame asks where an element is now. False if it's gone.
func (r Ref) Frame() (Rect, bool) {
	var x, y, w, h C.double
	if C.tl_ax_frame(r.c(), &x, &y, &w, &h) == 0 {
		return Rect{}, false
	}
	return Rect{float64(x), float64(y), float64(w), float64(h)}, true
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
	var raw C.tl_control
	C.tl_ax_control(r.c(), &raw)
	return Control{raw.found != 0, C.GoString(&raw.role[0]), C.GoString(&raw.label[0]), C.GoString(&raw.hints[0])}
}

// Related reports whether either element is inside the other.
func (r Ref) Related(other Ref) bool { return C.tl_ax_related(r.c(), other.c()) != 0 }

// InWeb reports whether an element is part of a web page.
func (r Ref) InWeb() bool { return C.tl_ax_in_web(r.c()) != 0 }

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

func infoFrom(raw *C.tl_element) Info {
	return Info{
		Role:     C.GoString(&raw.role[0]),
		Subrole:  C.GoString(&raw.subrole[0]),
		Label:    C.GoString(&raw.label[0]),
		Value:    C.GoString(&raw.value[0]),
		Frame:    Rect{float64(raw.x), float64(raw.y), float64(raw.w), float64(raw.h)},
		Enabled:  raw.enabled != 0,
		Focused:  raw.focused != 0,
		Selected: raw.selected != 0,
		Secure:   raw.secure != 0,
	}
}

// Info reads an element in one round trip to its app.
func (r Ref) Info() Info {
	var raw C.tl_element
	C.tl_ax_read(r.c(), &raw, nil)
	return infoFrom(&raw)
}

// InfoAndChildren also returns an array of what's inside: only the visible rows
// for a table. The caller must Release it.
func (r Ref) InfoAndChildren() (Info, Ref) {
	var raw C.tl_element
	var children C.CFTypeRef
	C.tl_ax_read(r.c(), &raw, &children)
	return infoFrom(&raw), Ref(children)
}
