//go:build darwin

package mac

import (
	"errors"
	"image"
	"log"
	"sync"
	"time"

	"toolazy/src/internal/surface"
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
	var raw [16]nativeDisplay
	displays := make([]Display, nativeDisplays(&raw[0], int32(len(raw))))
	for index := range displays {
		from := &raw[index]
		displays[index] = Display{
			uint32(from.id), Rect{X: float64(from.x), Y: float64(from.y), W: float64(from.w), H: float64(from.h)},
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
func (a Apps) c() (*int32, int32) {
	if !a.Limited {
		return nil, -1
	}
	pids := make([]int32, len(a.PIDs)+1) // never empty, so there's always a first item to point at
	for index, pid := range a.PIDs {
		pids[index] = int32(pid)
	}
	return &pids[0], int32(len(a.PIDs))
}

// capturing guards which apps the capture was last limited to.
var capturing struct {
	sync.Mutex
	limited bool
}

func init() { surface.Opened = leaveOutHosts }

// leaveOutHosts updates a running capture after a window host starts: each is a
// process of its own, and what it draws must not end up in the pictures.
func leaveOutHosts() {
	capturing.Lock()
	defer capturing.Unlock()
	if capturing.limited {
		return // it only shows the apps chosen
	}
	if err := refreshScreen(Apps{}); err != nil {
		log.Printf("Couldn't leave the overlay out of the screen capture: %v", err)
	}
}

// StartScreen starts streaming a display, scaled to width x height. It does
// nothing if that's already running, and replaces a stream of anything else.
func StartScreen(display uint32, apps Apps, width, height int) error {
	capturing.Lock()
	defer capturing.Unlock()
	capturing.limited = apps.Limited
	pids, count := apps.c()
	var reason [errorMax]byte
	if nativeScreenStart(uint32(display), pids, count, int32(width), int32(height), &reason[0], errorMax) == 0 {
		return errors.New(fromHost(&reason[0]))
	}
	return nil
}

// RefreshScreen re-reads running apps, needed after one launches.
func RefreshScreen(apps Apps) error {
	capturing.Lock()
	defer capturing.Unlock()
	capturing.limited = apps.Limited
	return refreshScreen(apps)
}

func refreshScreen(apps Apps) error {
	pids, count := apps.c()
	var reason [errorMax]byte
	if nativeScreenRefresh(pids, count, &reason[0], errorMax) == 0 {
		return errors.New(fromHost(&reason[0]))
	}
	return nil
}

// StopScreen ends the capture and forgets the newest picture.
func StopScreen() { nativeScreenStop() }

// Frame copies the newest picture, or returns nil if there is none yet.
func Frame(width, height int) *image.RGBA {
	if width <= 0 || height <= 0 {
		return nil
	}
	frame := image.NewRGBA(image.Rect(0, 0, width, height))
	if nativeScreenCopy((*byte)(&frame.Pix[0]), int32(width), int32(height)) == 0 {
		return nil
	}
	return frame
}

// LastChange is when the screen last changed noticeably.
func LastChange() time.Time { return time.UnixMicro(int64(nativeScreenLastChange() * 1e6)) }
