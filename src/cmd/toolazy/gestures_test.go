//go:build darwin || linux

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/gesture"
	"toolazy/src/internal/ink"
)

// TestMain doubles as the native host, for the tests that need one: with
// TOOLAZY_FAKE_HOST set, this program shows windows and has a camera.
func TestMain(m *testing.M) {
	if script := os.Getenv("TOOLAZY_FAKE_HOST"); script != "" {
		if len(os.Args) > 1 && os.Args[1] == "camera" {
			fakeCamera(script)
		}
		fakeWindow()
	}
	os.Exit(m.Run())
}

// fakeCamera sends 30 pictures a second, one per letter of the script. What a
// picture shows is in its first pixel. It ends at the end of the script, or on !
// as if access was refused.
func fakeCamera(script string) {
	for _, letter := range script {
		if letter == '!' {
			os.Exit(3)
		}
		pixels := make([]byte, 4*4*3)
		pixels[0] = byte(letter)
		binary.Write(os.Stdout, binary.LittleEndian, [4]uint32{4, 4, 0, uint32(len(pixels))})
		if _, err := os.Stdout.Write(pixels); err != nil {
			os.Exit(1)
		}
		time.Sleep(time.Second / 30)
	}
	os.Exit(0)
}

// fakeWindow takes tiles for a screen of 400 by 300.
func fakeWindow() {
	binary.Write(os.Stdout, binary.LittleEndian, [2]uint32{400, 300})
	for {
		var tile [4]uint32
		if binary.Read(os.Stdin, binary.LittleEndian, &tile) != nil {
			os.Exit(0)
		}
		if tile == [4]uint32{} {
			os.Stdout.Write([]byte{1})
			continue
		}
		io.CopyN(io.Discard, os.Stdin, int64(tile[2])*int64(tile[3])*4)
	}
}

// posed is a hand for a letter: p points, x pinches, o is open, 2 holds up two fingers, anything else is
// no hand.
func posed(picture *image.RGBA) (gesture.Hand, bool) {
	var spots [21]gesture.Spot
	for joint, at := range map[int][2]float64{0: {50, 100}, 4: {10, 60}, 5: {30, 60}, 6: {30, 45}, 8: {30, 20}, 9: {50, 60}, 17: {70, 60},
		10: {50, 45}, 12: {50, 70}, 14: {50, 45}, 16: {50, 70}, 18: {50, 45}, 20: {50, 70}} {
		spots[joint] = gesture.Spot{X: at[0], Y: at[1]}
	}
	switch picture.Pix[0] {
	case 'p':
	case 'x':
		spots[4] = spots[8]
	case '2':
		spots[12].Y = 20
	case 'o':
		spots[12].Y, spots[16].Y, spots[20].Y = 20, 20, 20
	default:
		return gesture.Hand{}, false
	}
	picture.Rect = image.Rect(0, 0, 100, 100) // as if it were large enough for this
	return gesture.Hand{Joints: spots, Shape: spots, Sure: 1}, true
}

// perform runs a script in front of the fake camera, and returns where it clicked
// and pointed.
func perform(t *testing.T, script string, change func(*hands)) (clicked, aimed []ink.Point, said string, err error) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOOLAZY_OVERLAY_HOST", program)
	t.Setenv("TOOLAZY_FAKE_HOST", script)
	h := hands{
		area: ink.Rect{X: 1000, W: 400, H: 300}, scale: 1, say: func(text string) { said += text },
		locate: posed,
		pointer: func(ink.Rect) (func(ink.Point, bool) error, func(), error) {
			return func(at ink.Point, click bool) error {
				if click {
					clicked = append(clicked, at)
				}
				return nil
			}, func() {}, nil
		},
		aimed: func(at ink.Point) { aimed = append(aimed, at) },
	}
	if change != nil {
		change(&h)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err = h.run(ctx)
	return clicked, aimed, said, err
}

func TestHandsClick(t *testing.T) {
	clicked, aimed, said, err := perform(t, strings.Repeat("p", 12)+strings.Repeat("x", 12)+"------", nil)
	if err == nil || !strings.Contains(err.Error(), "camera stopped") {
		t.Errorf("ended with %v", err)
	}
	// Mirrored, and on the display that starts at 1000.
	if len(clicked) != 1 || clicked[0].X < 1275 || clicked[0].X > 1285 || clicked[0].Y < 55 || clicked[0].Y > 65 {
		t.Errorf("clicked %v", clicked)
	}
	if len(aimed) < 12 || said != handHelp {
		t.Errorf("aimed %d times, said %q", len(aimed), said)
	}
}

// TestHandsSignForPen picks the pen with a sign or by name, and then a pinch draws
// instead of clicking.
func TestHandsSignForPen(t *testing.T) {
	aimAndPinch := strings.Repeat("p", 12) + strings.Repeat("x", 12)
	if clicked, aimed, _, _ := perform(t, strings.Repeat("2", 20)+aimAndPinch, nil); len(clicked) != 0 || len(aimed) < 12 {
		t.Errorf("after a sign: clicked %v and aimed %d times", clicked, len(aimed))
	}
	byName := make(chan gesture.Tool, 1)
	byName <- gesture.Pen
	if clicked, aimed, _, _ := perform(t, aimAndPinch, func(h *hands) { h.pick = byName }); len(clicked) != 0 || len(aimed) < 12 {
		t.Errorf("by name: clicked %v and aimed %d times", clicked, len(aimed))
	}
}

// TestHandsKeepOff does nothing while TooLazy acts or asks for approval.
func TestHandsKeepOff(t *testing.T) {
	clicked, aimed, _, _ := perform(t, strings.Repeat("p", 12)+strings.Repeat("x", 12), func(h *hands) {
		h.busy = func() bool { return true }
	})
	if len(clicked)+len(aimed) != 0 {
		t.Errorf("clicked %v and aimed %v", clicked, aimed)
	}
}

func TestCameraRefused(t *testing.T) {
	if _, _, said, err := perform(t, "!", nil); !errors.Is(err, errNoCamera) || said != "" {
		t.Errorf("%v, after saying %q", err, said)
	}
}
