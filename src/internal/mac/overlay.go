//go:build darwin

package mac

import (
	"time"
	"toolazy/src/internal/ink"
)

// Prepare sets up the app, without a Dock icon. Call it on the main thread,
// before Run.
func Prepare() {
	nativePrepare()

}

// Run hands the main thread to macOS, which needs it for the overlay and the
// approval prompt. It never returns.
func Run() { nativeRun() }

type MarkKind = ink.MarkKind
type Style = ink.Style
type Mark = ink.Mark

const (
	Circle    = ink.Circle
	Arrow     = ink.Arrow
	Text      = ink.Caption
	Box       = ink.Box
	Line      = ink.Line
	Connector = ink.Connector
)

func optionalString(value string) *byte {
	if value == "" {
		return nil
	}
	return terminated(value)
}

// rawMarks converts marks for a call into C. It is never empty, so there's always
// a first item to point at.
func rawMarks(marks []Mark) (raw []nativeMark) {
	raw = make([]nativeMark, len(marks)+1)
	for index, mark := range marks {
		raw[index] = nativeMark{
			kind: int32(mark.Kind), label: optionalString(mark.Label),
			color: optionalString(mark.Style.Color), fill: optionalString(mark.Style.Fill),
			background: optionalString(mark.Style.Background), font: optionalString(mark.Style.Font),
			font_size: float64(mark.Style.FontSize), stroke_width: float64(mark.Style.StrokeWidth), inside: flag(mark.Style.Inside),
			x: float64(mark.Area.X), y: float64(mark.Area.Y), w: float64(mark.Area.W), h: float64(mark.Area.H),
		}
	}
	return raw

}

// ShowNotes replaces the notes, which the person can drag and close. Only the
// position and label of a mark matter here.
func ShowNotes(notes []Mark) {
	raw := rawMarks(notes)

	nativeNotesShow(&raw[0], int32(len(notes)))
}

// Notes is how many notes are open.
func Notes() int { return int(nativeNotesCount()) }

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
	cTitle, cDetail, cAlways := terminated(title), terminated(detail), terminated(always)
	nativeApproveStart(cTitle, cDetail, cAlways, float64(timeout.Seconds()))
	for {
		switch nativeApprovePoll() {
		case 1:
			return Allowed
		case 2:
			return Declined
		case 3:
			return AllowedAlways
		}
		if cancelled() {
			nativeApproveCancel()
			return Declined
		}
		time.Sleep(20 * time.Millisecond)
	}
}
