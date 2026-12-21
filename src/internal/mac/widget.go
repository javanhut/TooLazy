//go:build darwin

package mac

import (
	"errors"
	"image"
)

// Mood is what the widget shows the AI to be doing.
type Mood int

const (
	Asleep    Mood = TL_MOOD_ASLEEP
	Listening Mood = TL_MOOD_LISTENING
	Thinking  Mood = TL_MOOD_THINKING
	Acting    Mood = TL_MOOD_ACTING
	Asking    Mood = TL_MOOD_ASKING
	Speaking  Mood = TL_MOOD_SPEAKING
	Paused    Mood = TL_MOOD_PAUSED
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

func (w Widget) c() (state nativeWidgetState) {
	caption := terminated(w.Caption)
	return nativeWidgetState{
		mood: int32(w.Mood), microphone: flag(w.Microphone), working: flag(w.Working), paused: flag(w.Paused),
		level: float64(w.Level), caption: caption,
	}
}

// ShowWidget puts the widget on the screen. canListen adds its microphone, canAsk
// its text field.
func ShowWidget(canListen, canAsk bool) { nativeWidgetInit(flag(canListen), flag(canAsk)) }

// SetWidgetVisible hides the widget or brings it back, once it's there.
func SetWidgetVisible(visible bool) { nativeWidgetShow(flag(visible)) }

// WidgetVisible is whether it's showing. The person can hide it at any time.
func WidgetVisible() bool { return nativeWidgetVisible() != 0 }

// SetWidget updates it.
func SetWidget(widget Widget) {
	state := widget.c()

	nativeWidgetSet(&state)
}

// StyleCaptions has captions use a font (system, rounded, serif, mono or an
// installed one), a size in points and colors as 0xRRGGBB, from now on.
func StyleCaptions(font string, size float64, color, background int) error {
	cFont := terminated(font)
	var reason [errorMax]byte
	if nativeCaptionStyle(cFont, float64(size), int32(color), int32(background), &reason[0], errorMax) == 0 {
		return errors.New(fromHost(&reason[0]))
	}
	return nil
}

// AvoidWidget moves the widget out of the way if it's at a point, and reports
// whether it was.
func AvoidWidget(point Point) bool {
	return nativeWidgetAvoid(float64(point.X), float64(point.Y)) != 0
}

// RenderWidget draws the widget into an image instead of on the screen, seconds
// into its animation.
func RenderWidget(widget Widget, seconds float64, width, height int) *image.RGBA {
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	state := widget.c()

	if nativeWidgetRender(&state, float64(seconds), int32(width), int32(height), (*byte)(&picture.Pix[0])) == 0 {
		return nil
	}
	return picture
}

// The companion is a paw beside the pointer that shows the AI is moving it. It goes
// away by itself.
func MoveCompanion(point Point)  { nativeCompanionMove(float64(point.X), float64(point.Y)) }
func ClickCompanion(point Point) { nativeCompanionClick(float64(point.X), float64(point.Y)) }
func HideCompanion()             { nativeCompanionHide() }
