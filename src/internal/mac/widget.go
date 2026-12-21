package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

import (
	"image"
	"unsafe"
)

// Mood is what the widget shows the AI to be doing.
type Mood int

const (
	Asleep    Mood = C.TL_MOOD_ASLEEP
	Listening Mood = C.TL_MOOD_LISTENING
	Thinking  Mood = C.TL_MOOD_THINKING
	Acting    Mood = C.TL_MOOD_ACTING
	Asking    Mood = C.TL_MOOD_ASKING
	Speaking  Mood = C.TL_MOOD_SPEAKING
	Paused    Mood = C.TL_MOOD_PAUSED
)

// Widget is what the widget shows.
type Widget struct {
	Mood       Mood
	Microphone bool // on
	Working    bool // there's a task to pause or stop
	Paused     bool
	Level      float64 // how loud the person is, from 0 to 1
	Caption    string
}

func (w Widget) c() (state C.tl_widget_state, free func()) {
	caption := C.CString(w.Caption)
	return C.tl_widget_state{
		mood: C.int(w.Mood), microphone: flag(w.Microphone), working: flag(w.Working), paused: flag(w.Paused),
		level: C.double(w.Level), caption: caption,
	}, func() { C.free(unsafe.Pointer(caption)) }
}

// ShowWidget puts the widget on the screen. canListen adds its microphone, canAsk
// its text field.
func ShowWidget(canListen, canAsk bool) { C.tl_widget_init(flag(canListen), flag(canAsk)) }

// SetWidgetVisible hides the widget or brings it back, once it's there.
func SetWidgetVisible(visible bool) { C.tl_widget_show(flag(visible)) }

// WidgetVisible is whether it's showing. The person can hide it at any time.
func WidgetVisible() bool { return C.tl_widget_visible() != 0 }

// SetWidget updates it.
func SetWidget(widget Widget) {
	state, free := widget.c()
	defer free()
	C.tl_widget_set(&state)
}

// AvoidWidget moves the widget out of the way if it's at a point, and reports
// whether it was.
func AvoidWidget(point Point) bool {
	return C.tl_widget_avoid(C.double(point.X), C.double(point.Y)) != 0
}

// RenderWidget draws the widget into an image instead of on the screen, seconds
// into its animation.
func RenderWidget(widget Widget, seconds float64, width, height int) *image.RGBA {
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	state, free := widget.c()
	defer free()
	if C.tl_widget_render(&state, C.double(seconds), C.int(width), C.int(height), (*C.uchar)(&picture.Pix[0])) == 0 {
		return nil
	}
	return picture
}

// The companion is a paw beside the pointer that shows the AI is moving it. It goes
// away by itself.
func MoveCompanion(point Point)  { C.tl_companion_move(C.double(point.X), C.double(point.Y)) }
func ClickCompanion(point Point) { C.tl_companion_click(C.double(point.X), C.double(point.Y)) }
func HideCompanion()             { C.tl_companion_hide() }
