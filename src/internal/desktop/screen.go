package desktop

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
)

// Screen is the display being used, streamed continuously. Always having the
// newest frame, and knowing when the screen last changed, replaces a slow "act,
// sleep, take a screenshot" cycle.
type Screen struct {
	Display       mac.Display
	Bounds        mac.Rect // in global points
	Width, Height int      // of the image the model sees
}

func newScreen(display mac.Display) Screen {
	bounds := display.Bounds
	scale := min(1, 1280/max(bounds.W, bounds.H))
	return Screen{display, bounds, int(math.Round(bounds.W * scale)), int(math.Round(bounds.H * scale))}
}

// pixel is where a point on the screen is in the image.
func (s Screen) pixel(point mac.Point) (x, y int) {
	at := convert(point, s.Bounds, mac.Rect{W: float64(s.Width), H: float64(s.Height)})
	return int(at.X), int(at.Y)
}

// encodeFrame makes a JPEG of a frame, or nil if there is none.
func encodeFrame(frame *image.RGBA) []byte {
	if frame == nil {
		return nil
	}
	var data bytes.Buffer
	if err := jpeg.Encode(&data, frame, &jpeg.Options{Quality: 70}); err != nil {
		notice.Logf("Couldn't encode the screenshot: %v", err)
		return nil
	}
	return data.Bytes()
}

// settling says how long to wait for the screen: quiet is how long it must stay
// still after a change, appear how long to give a change to start, and limit
// when to stop waiting. blind is how long to wait if the screen can't be watched.
type settling struct{ quiet, appear, limit, blind time.Duration }

var (
	betweenSteps = settling{60 * time.Millisecond, 60 * time.Millisecond, 800 * time.Millisecond, 250 * time.Millisecond}
	afterBatch   = settling{100 * time.Millisecond, 150 * time.Millisecond, 1500 * time.Millisecond, 500 * time.Millisecond}
)

// wait returns once the screen has reacted to something done at start and then
// gone quiet.
func (s settling) wait(start time.Time, lastChange func() time.Time) {
	for !s.done(time.Now(), start, lastChange()) {
		time.Sleep(10 * time.Millisecond)
	}
}

func (s settling) done(now, start, lastChange time.Time) bool {
	elapsed := now.Sub(start)
	if elapsed >= s.limit {
		return true
	}
	if lastChange.After(start) {
		return now.Sub(lastChange) >= s.quiet
	}
	return elapsed >= s.appear
}
