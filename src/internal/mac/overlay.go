package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

import (
	"image"
	"time"
	"unsafe"
)

// Prepare sets up the app, without a Dock icon. Call it on the main thread,
// before Run.
func Prepare() {
	C.tl_prepare()
	C.tl_overlay_init()
}

// Run hands the main thread to macOS, which needs it for the overlay and the
// approval prompt. It never returns.
func Run() { C.tl_run() }

// MarkKind is a shape that can be drawn on the screen.
type MarkKind int

const (
	Circle MarkKind = iota
	Arrow
	Text
	Box
	Line
	Connector
)

// Style holds optional drawing overrides. Zero values preserve the guide style.
type Style struct {
	Color, Fill, Background, Font string
	FontSize, StrokeWidth         float64
}

// Mark is one shape. Only circles and boxes use the size of their area. A line
// goes from its corner to the opposite one, so its size can be negative.
type Mark struct {
	Kind  MarkKind
	Area  Rect
	Label string
	Style Style
}

// SetActive shows or hides the "AI in control" badge.
func SetActive(active bool) { C.tl_overlay_active(flag(active)) }

func optionalString(value string) *C.char {
	if value == "" {
		return nil
	}
	return C.CString(value)
}

// rawMarks converts marks for a call into C. It is never empty, so there's always
// a first item to point at. free releases the labels.
func rawMarks(marks []Mark) (raw []C.tl_mark, free func()) {
	raw = make([]C.tl_mark, len(marks)+1)
	for index, mark := range marks {
		raw[index] = C.tl_mark{
			kind: C.int(mark.Kind), label: optionalString(mark.Label),
			color: optionalString(mark.Style.Color), fill: optionalString(mark.Style.Fill),
			background: optionalString(mark.Style.Background), font: optionalString(mark.Style.Font),
			font_size: C.double(mark.Style.FontSize), stroke_width: C.double(mark.Style.StrokeWidth),
			x: C.double(mark.Area.X), y: C.double(mark.Area.Y), w: C.double(mark.Area.W), h: C.double(mark.Area.H),
		}
	}
	return raw, func() {
		for _, mark := range raw {
			C.free(unsafe.Pointer(mark.label))
			C.free(unsafe.Pointer(mark.color))
			C.free(unsafe.Pointer(mark.fill))
			C.free(unsafe.Pointer(mark.background))
			C.free(unsafe.Pointer(mark.font))
		}
	}
}

// Show replaces whatever is drawn.
func Show(marks []Mark) {
	raw, free := rawMarks(marks)
	defer free()
	C.tl_overlay_show(&raw[0], C.int(len(marks)))
}

// PlaceOverlay moves the drawing to a display, given its area.
func PlaceOverlay(area Rect) {
	C.tl_overlay_place(C.double(area.X), C.double(area.Y), C.double(area.W), C.double(area.H))
}

// RenderOverlay draws what Show would into an image instead of on the screen.
func RenderOverlay(marks []Mark, active bool, width, height int) *image.RGBA {
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	raw, free := rawMarks(marks)
	defer free()
	if C.tl_overlay_render(&raw[0], C.int(len(marks)), flag(active), C.int(width), C.int(height), (*C.uchar)(&picture.Pix[0])) == 0 {
		return nil
	}
	return picture
}

// ShowNotes replaces the notes, which the person can drag and close. Only the
// position and label of a mark matter here.
func ShowNotes(notes []Mark) {
	raw, free := rawMarks(notes)
	defer free()
	C.tl_notes_show(&raw[0], C.int(len(notes)))
}

// Notes is how many notes are open.
func Notes() int { return int(C.tl_notes_count()) }

// Answer is what the person chose.
type Answer int

const (
	Declined Answer = iota
	Allowed
	AllowedAlways
)

// Approve asks the person and waits. Anything but a click on one of the allowing
// buttons, including no answer, means no. always is the title of a third button,
// or empty for none. The prompt closes, declined, once cancelled reports true.
func Approve(title, detail, always string, timeout time.Duration, cancelled func() bool) Answer {
	cTitle, cDetail, cAlways := C.CString(title), C.CString(detail), C.CString(always)
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cDetail))
	defer C.free(unsafe.Pointer(cAlways))
	C.tl_approve_start(cTitle, cDetail, cAlways, C.double(timeout.Seconds()))
	for {
		switch C.tl_approve_poll() {
		case 1:
			return Allowed
		case 2:
			return Declined
		case 3:
			return AllowedAlways
		}
		if cancelled() {
			C.tl_approve_cancel()
			return Declined
		}
		time.Sleep(20 * time.Millisecond)
	}
}
