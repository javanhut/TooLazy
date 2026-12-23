//go:build linux || darwin

package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"toolazy/src/internal/gesture"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/surface"
)

const handHelp = "Camera on. Point to aim, and touch thumb and finger to click. Hold up two fingers for the pen, three for the eraser, and the same again to go back. Sweep an open hand down to undo."

// errNoCamera is when the person or the system doesn't allow the camera.
var errNoCamera = errors.New("TooLazy may not use the camera. Allow it in System Settings, Privacy & Security, Camera, then turn it on again")

// gestureCommand is `toolazy gestures`: control by hand, without a model.
func gestureCommand(area ink.Rect, scale float64) {
	flags := flag.NewFlagSet("gestures", flag.ExitOnError)
	camera := flags.Uint("camera", 0, "camera index")
	preview := flags.Bool("preview", false, "show aim and ink without moving or clicking the system pointer")
	h := hands{area: area, scale: scale, target: target}
	draw := flags.Bool("draw", false, "start with the pen")
	flags.BoolVar(&h.control.Unmirrored, "unmirrored", false, "for a camera that doesn't face you")
	flags.Float64Var(&h.control.Margin, "margin", handMargin, "part of the picture to leave out on each side (0 to 0.4)")
	flags.Parse(os.Args[2:])
	if flags.NArg() != 0 || !(h.control.Margin >= 0 && h.control.Margin <= .4) || *camera > 65535 {
		flags.Usage()
		os.Exit(2)
	}
	h.camera = *camera
	if *draw {
		h.control.Tool = gesture.Pen
	}
	h.say = func(text string) { fmt.Fprintln(os.Stderr, text) }
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !*preview {
		h.pointer = func(area ink.Rect) (func(ink.Point, bool) error, func(), error) { return openPointer(ctx, area) }
	}
	if err := h.run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// handMargin leaves room at the edges, so the hand stays in the picture while it
// points at the edge of the screen.
const handMargin = 0.15

// hands lets the person point, click and draw in front of the camera. Pictures
// are looked at in memory here and then dropped.
type hands struct {
	area    ink.Rect // empty for the whole output of the host
	scale   float64
	camera  uint
	control gesture.Controller

	// pointer opens the system pointer: what it returns moves it, and clicks. Nil
	// leaves the pointer alone.
	pointer func(ink.Rect) (move func(ink.Point, bool) error, close func(), err error)
	// target is what a click at a point would hit, to outline it.
	target func(ink.Point) ink.Rect
	// busy is whether to keep off, such as while TooLazy itself acts or asks
	// something. aimed hears where the person points. Both may be nil.
	busy  func() bool
	aimed func(ink.Point)
	say   func(string)
	// clear takes a request to wipe what was drawn by hand.
	clear chan struct{}
	// pick takes the tool to go on with.
	pick chan gesture.Tool
	// locate finds the hand in a picture. Nil for the real tracker.
	locate func(*image.RGBA) (gesture.Hand, bool)
}

// shot is a picture and when it came.
type shot struct {
	picture *image.RGBA
	at      time.Time
	err     error
}

// canvasOnly paints without showing it: the loop does that once per picture.
type canvasOnly struct{ *ink.Canvas }

func (c canvasOnly) DrawInk(op ink.Op, clip ink.Rect) ink.Rect { return c.Paint(op, clip) }
func (c canvasOnly) ClearInk(area ink.Rect) {
	if area.Empty() {
		area = c.Area
	}
	c.Paint(ink.Op{Kind: ink.Erase, Area: area}, ink.Rect{})
}
func (canvasOnly) ShowNib(bool, ink.Point, string) {}

const (
	penWidth = 2.5
	// rubberWidth is how wide the eraser is. The ring around it is just as wide.
	rubberWidth = 24.0
	// stale is how old a picture may be and still do something.
	stale = 200 * time.Millisecond
)

// run goes on until the context ends or the camera does.
func (h *hands) run(ctx context.Context) error {
	if h.locate == nil {
		tracker, err := gesture.NewTracker()
		if err != nil {
			return err
		}
		h.locate = tracker.Locate
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	window, err := surface.Open(h.area, h.scale, -1)
	if err != nil {
		return err
	}
	defer window.Close()
	if h.area.Empty() {
		h.area = ink.Rect{W: float64(window.Width) / h.scale, H: float64(window.Height) / h.scale}
	}
	var move func(ink.Point, bool) error
	if h.pointer != nil {
		opened, closePointer, err := h.pointer(h.area)
		if err != nil {
			return err
		}
		defer closePointer()
		move = opened
	}
	shots, wait, err := openCamera(ctx, h.camera)
	if err != nil {
		return err
	}
	defer func() { stop(); wait() }()

	canvas := ink.New(h.area, h.scale)
	scene := &ink.Scene{Bounds: h.area, Space: h.area, Host: canvasOnly{canvas}}
	view := handView{canvas: canvas, window: window, screen: h.area}
	tool, picked := h.control.Tool, time.Now()
	quiet := time.NewTicker(250 * time.Millisecond)
	defer quiet.Stop()
	started := false
	var latest, checked time.Time
	var outlined ink.Rect
	for {
		var action gesture.Action
		select {
		case <-ctx.Done():
			return nil
		case <-h.clear:
			scene.Clear()
		case picked := <-h.pick:
			h.control.Tool = picked
			h.control.Reset()
		case <-quiet.C:
			if time.Since(latest) < stale {
				continue
			}
			h.control.Reset()
		case got := <-shots:
			if got.err != nil {
				return got.err
			}
			if !started {
				started = true
				h.say(handHelp)
			}
			latest = got.at
			if h.busy != nil && h.busy() {
				h.control.Reset()
				break
			}
			hand, ok := h.locate(got.picture)
			switch {
			case time.Since(got.at) >= stale:
				h.control.Reset()
			case ok:
				action = h.control.Update(hand, got.picture.Rect.Dx(), got.picture.Rect.Dy(), got.at)
			default:
				action = h.control.Missing(got.at)
			}
			// It may have become busy while this picture was looked at.
			if h.busy != nil && h.busy() {
				action = gesture.Action{}
			}
		}

		at := ink.Point{X: h.area.X + action.Aim.X*(h.area.W-1), Y: h.area.Y + action.Aim.Y*(h.area.H-1)}
		if h.control.Tool != tool {
			tool, picked = h.control.Tool, time.Now()
		}
		color, outline := handTools[tool].color, ink.Rect{}
		if action.Undo {
			scene.Undo()
		}
		if action.Visible {
			if h.aimed != nil && action.Aiming {
				h.aimed(at)
			}
			switch {
			case action.Ink && tool == gesture.Eraser:
				scene.Rub(at, rubberWidth, !action.Continue)
			case action.Ink:
				scene.Stroke(at, penWidth, color, !action.Continue)
			case tool == gesture.Pointer:
				if move != nil {
					if err := move(at, action.Click); err != nil {
						return err
					}
				}
				if h.target != nil && time.Since(checked) > 150*time.Millisecond {
					outlined, checked = h.target(at), time.Now()
				}
				if outlined.Contains(at) {
					outline = outlined
				}
			}
		}
		if err := view.show(at, action.Visible, outline, paletteNow(tool, action, time.Since(picked))); err != nil {
			return err
		}
	}
}

// handView shows the drawing, with a ring where the person points, an outline
// around what's there, and the tools. Those are never part of the drawing.
type handView struct {
	canvas        *ink.Canvas
	window        *surface.Window
	screen        ink.Rect
	ring, outline ink.Rect
	tools         palette
}

func (v *handView) show(at ink.Point, visible bool, outline ink.Rect, tools palette) error {
	ring, size := ink.Rect{}, 10.0
	if tools.tool == gesture.Eraser {
		size = rubberWidth - 20 // so with what Guide adds, it shows what will be erased
	}
	if visible {
		ring = ink.Rect{X: at.X - size/2, Y: at.Y - size/2, W: size, H: size}
	}
	// Guide draws 10 around what it marks, and its line goes a little beyond.
	for _, old := range []ink.Rect{v.ring, v.outline, ring, outline} {
		if !old.Empty() {
			v.canvas.Damage(v.canvas.Pixels(ink.Rect{X: old.X - 14, Y: old.Y - 14, W: old.W + 28, H: old.H + 28}))
		}
	}
	if tools != v.tools {
		v.canvas.Damage(v.canvas.Pixels(paletteArea(v.screen)))
	}
	v.ring, v.outline, v.tools = ring, outline, tools
	return v.window.Present(v.canvas, func(tile *image.RGBA) {
		over := ink.New(v.canvas.Logical(tile.Bounds()), v.canvas.Scale)
		over.Image.Pix = tile.Pix
		tools.draw(over, v.screen)
		style := ink.Style{Color: handTools[tools.tool].color, StrokeWidth: 3}
		if !ring.Empty() {
			over.Guide(ink.Mark{Kind: ink.Circle, Area: ring, Style: style})
		}
		if !outline.Empty() {
			over.Guide(ink.Mark{Kind: ink.Box, Area: outline, Style: style})
		}
	})
}

// openCamera has the host turn on the camera, which asks for permission the first
// time. Only the newest picture is kept, so a delay never replays old gestures.
func openCamera(ctx context.Context, index uint) (<-chan shot, func(), error) {
	command := exec.CommandContext(ctx, surface.HostPath(), "camera", strconv.FormatUint(uint64(index), 10))
	command.Stderr = os.Stderr
	out, err := command.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := command.Start(); err != nil {
		return nil, nil, fmt.Errorf("start the camera host: %w", err)
	}
	shots, done := make(chan shot, 1), make(chan struct{})
	go func() {
		defer close(done)
		reader := bufio.NewReaderSize(out, 1<<20)
		for {
			picture, err := gesture.ReadFrame(reader)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					command.Process.Kill() // it isn't making sense
				}
				var exit *exec.ExitError
				if ended := command.Wait(); errors.As(ended, &exit) && exit.ExitCode() == 3 {
					err = errNoCamera
				} else {
					err = errors.New("the camera stopped. If it never started, check that it's connected, and rebuild the host with scripts/build-overlay.sh")
				}
			}
			select {
			case <-shots:
			default:
			}
			shots <- shot{picture, time.Now(), err}
			if err != nil {
				return
			}
		}
	}()
	return shots, func() { <-done }, nil
}
