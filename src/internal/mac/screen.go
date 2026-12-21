package mac

// #include "mac.h"
import "C"

import (
	"errors"
	"image"
	"time"
)

const errorMax = 512

// Display is one screen.
type Display struct {
	ID     uint32
	Bounds Rect    // in global points
	Scale  float64 // pixels per point
	Main   bool
}

// Displays lists the screens that are on, the main one first.
func Displays() []Display {
	var raw [16]C.tl_display
	displays := make([]Display, C.tl_displays(&raw[0], C.int(len(raw))))
	for index := range displays {
		from := &raw[index]
		displays[index] = Display{
			uint32(from.id), Rect{float64(from.x), float64(from.y), float64(from.w), float64(from.h)},
			float64(from.scale), from.main != 0,
		}
	}
	return displays
}

// Apps chooses what capture may see. With Limited set, only those processes,
// even if there are none.
type Apps struct {
	Limited bool
	PIDs    []int
}

// c converts for a call into C: a count of -1 means no limit.
func (a Apps) c() (*C.int, C.int) {
	if !a.Limited {
		return nil, -1
	}
	pids := make([]C.int, len(a.PIDs)+1) // never empty, so there's always a first item to point at
	for index, pid := range a.PIDs {
		pids[index] = C.int(pid)
	}
	return &pids[0], C.int(len(a.PIDs))
}

// StartScreen starts streaming a display, scaled to width x height. It does
// nothing if that's already running, and replaces a stream of anything else.
func StartScreen(display uint32, apps Apps, width, height int) error {
	pids, count := apps.c()
	var reason [errorMax]C.char
	if C.tl_screen_start(C.uint32_t(display), pids, count, C.int(width), C.int(height), &reason[0], errorMax) == 0 {
		return errors.New(C.GoString(&reason[0]))
	}
	return nil
}

// RefreshScreen re-reads running apps, needed after one launches.
func RefreshScreen(apps Apps) error {
	pids, count := apps.c()
	var reason [errorMax]C.char
	if C.tl_screen_refresh(pids, count, &reason[0], errorMax) == 0 {
		return errors.New(C.GoString(&reason[0]))
	}
	return nil
}

// StopScreen ends the capture and forgets the newest picture.
func StopScreen() { C.tl_screen_stop() }

// Frame copies the newest picture, or returns nil if there is none yet.
func Frame(width, height int) *image.RGBA {
	if width <= 0 || height <= 0 {
		return nil
	}
	frame := image.NewRGBA(image.Rect(0, 0, width, height))
	if C.tl_screen_copy((*C.uchar)(&frame.Pix[0]), C.int(width), C.int(height)) == 0 {
		return nil
	}
	return frame
}

// LastChange is when the screen last changed noticeably.
func LastChange() time.Time { return time.UnixMicro(int64(C.tl_screen_last_change() * 1e6)) }
