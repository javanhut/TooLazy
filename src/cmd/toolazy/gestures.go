//go:build linux || darwin

package main

import (
	"context"
	"flag"
	"fmt"
	"image"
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

func gestureCommand(area ink.Rect, scale float64) {
	flags := flag.NewFlagSet("gestures", flag.ExitOnError)
	camera := flags.Uint("camera", 0, "camera index")
	preview := flags.Bool("preview", false, "show aim and ink without moving or clicking the system pointer")
	var c gesture.Controller
	flags.BoolVar(&c.Draw, "draw", false, "start in drawing mode")
	flags.BoolVar(&c.Unmirrored, "unmirrored", false, "disable selfie mirroring")
	flags.Float64Var(&c.Margin, "margin", .15, "fraction trimmed from each side of the camera frame (0 to 0.4)")
	flags.Parse(os.Args[2:])
	if flags.NArg() != 0 || !(c.Margin >= 0 && c.Margin <= .4) || *camera > 65535 {
		flags.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := gestures(ctx, area, scale, &c, *camera, *preview); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type sample struct {
	img *image.RGBA
	at  time.Time
	err error
}

func gestures(ctx context.Context, area ink.Rect, scale float64, c *gesture.Controller, index uint, preview bool) error {
	detector, err := gesture.NewTracker()
	if err != nil {
		return err
	}

	window, err := surface.Open(area, scale, -1)
	if err != nil {
		return err
	}
	defer window.Close()
	if area.Empty() {
		area = ink.Rect{W: float64(window.Width) / scale, H: float64(window.Height) / scale}
	}
	var move func(ink.Point, bool) error
	if !preview {
		var closeHost func()
		move, closeHost, err = openPointer(ctx, area)
		if err != nil {
			return err
		}
		defer closeHost()
	}
	camera := exec.CommandContext(ctx, surface.HostPath(), "camera", strconv.FormatUint(uint64(index), 10))
	camera.Stderr = os.Stderr
	out, err := camera.StdoutPipe()
	if err != nil {
		return err
	}
	if err = camera.Start(); err != nil {
		return err
	}
	defer func() { camera.Process.Kill(); camera.Wait() }()
	fmt.Fprintln(os.Stderr, "Point to aim, pinch to click or draw. Open palm pauses. Swipe right for ink, left for pointer. Ctrl-C stops capture.")
	// Only the newest frame may drive input. Never replay a backlog of clicks.
	frames := make(chan sample, 1)
	go func() {
		for {
			img, err := gesture.ReadFrame(out)
			select {
			case <-frames:
			default:
			}
			frames <- sample{img, time.Now(), err}
			if err != nil {
				return
			}
		}
	}()
	canvas := ink.New(area, scale)
	var oldRing, oldTarget ink.Rect
	var last ink.Point
	var checked time.Time
	timeout := time.NewTicker(250 * time.Millisecond)
	defer timeout.Stop()
	var received time.Time
	for {
		var a gesture.Action
		select {
		case <-ctx.Done():
			return nil
		case <-timeout.C:
			if time.Since(received) < 250*time.Millisecond {
				continue
			}
			c.Reset()
		case f := <-frames:
			if f.err != nil {
				return fmt.Errorf("camera stopped: %w", f.err)
			}
			received = f.at
			h, ok := gesture.Locate(detector, f.img)
			if ok && time.Since(f.at) < 200*time.Millisecond {
				a = c.Update(h, f.img.Rect.Dx(), f.img.Rect.Dy(), f.at)
			} else {
				c.Reset()
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		pos := ink.Point{X: area.X + a.Aim.X*(area.W-1), Y: area.Y + a.Aim.Y*(area.H-1)}
		color := "#00C5FF"
		if c.Draw {
			color = "#FF7030"
		}
		ring, box := ink.Rect{}, ink.Rect{}
		if a.Visible {
			ring = ink.Rect{X: pos.X - 13, Y: pos.Y - 13, W: 26, H: 26}
			if a.Ink {
				points := []ink.Point{pos}
				if a.Continue {
					points = []ink.Point{last, pos}
				}
				canvas.Paint(ink.Op{Kind: ink.Stroke, Points: points, Width: 4, Color: color}, ink.Rect{})
			} else if !c.Draw {
				if move != nil {
					if err = move(pos, a.Click); err != nil {
						return err
					}
				}
				if time.Since(checked) > 150*time.Millisecond {
					box = target(pos)
					checked = time.Now()
				} else if oldTarget.Contains(pos) {
					box = oldTarget
				}
			}
			last = pos
		}
		for _, r := range []ink.Rect{oldRing, oldTarget, ring, box} {
			if !r.Empty() {
				r.X -= 4
				r.Y -= 4
				r.W += 8
				r.H += 8
				canvas.Damage(canvas.Pixels(r))
			}
		}
		oldRing, oldTarget = ring, box
		err = window.Present(canvas, func(tile *image.RGBA) {
			pen := ink.New(canvas.Logical(tile.Bounds()), scale)
			pen.Image.Pix = tile.Pix
			style := ink.Style{Color: color, StrokeWidth: 3}
			if !ring.Empty() {
				pen.Guide(ink.Mark{Kind: ink.Circle, Area: ring, Style: style})
			}
			if !box.Empty() {
				pen.Guide(ink.Mark{Kind: ink.Box, Area: box, Style: style})
			}
		})
		if err != nil {
			return err
		}
	}
}
