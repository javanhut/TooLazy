// Package surface sends completed pixel tiles to a window host. Each connection
// belongs to a single canvas. Empty frames are never submitted.
package surface

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os"
	"os/exec"
	"time"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/nativehost"
)

type Window struct {
	cmd           *exec.Cmd
	in            io.WriteCloser
	writer        *bufio.Writer
	out           io.ReadCloser
	Width, Height int
}

// Opened, if set, is called after a window host starts and before it shows anything.
var Opened func()

func HostPath() string {
	path := os.Getenv("TOOLAZY_OVERLAY_HOST")
	if path == "" {
		path = nativehost.Find("toolazy-overlay")
	}
	return path
}
func start(args ...string) (*Window, error) {
	cmd := exec.Command(HostPath(), args...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("start overlay host: %w", err)
	}
	win := &Window{cmd: cmd, in: in, out: out, writer: bufio.NewWriterSize(in, 256*1024)}
	var dim [2]uint32
	_ = out.(*os.File).SetReadDeadline(time.Now().Add(8 * time.Second))
	err = binary.Read(out, binary.LittleEndian, &dim)
	if err != nil || dim[0] == 0 || dim[1] == 0 || uint64(dim[0])*uint64(dim[1]) > 128<<20 {
		win.Close()
		return nil, errors.New("overlay unavailable. Check the host and compositor support")
	}
	win.Width, win.Height = int(dim[0]), int(dim[1])
	if Opened != nil {
		Opened()
	}
	return win, nil
}
func (w *Window) Close() {
	if w == nil {
		return
	}
	w.in.Close()
	timeout := time.AfterFunc(2*time.Second, func() { w.cmd.Process.Kill() })
	_ = w.cmd.Wait()
	timeout.Stop()
}
func (w *Window) Present(c *ink.Canvas, extra func(*image.RGBA)) error {
	if w.Width != c.Image.Rect.Dx() || w.Height != c.Image.Rect.Dy() {
		return errors.New("overlay size changed")
	}
	any := false
	_ = w.in.(*os.File).SetWriteDeadline(time.Now().Add(5 * time.Second))
	c.Flush(func(r image.Rectangle) {
		any = true
		tile := image.NewRGBA(r)
		draw.Draw(tile, r, c.Image, r.Min, draw.Src)
		if extra != nil {
			extra(tile)
		}
		binary.Write(w.writer, binary.LittleEndian, [4]uint32{uint32(r.Min.X), uint32(r.Min.Y), uint32(r.Dx()), uint32(r.Dy())})
		w.writer.Write(tile.Pix)
	})
	if !any {
		return nil
	}
	w.writer.Write(make([]byte, 16))
	if err := w.writer.Flush(); err != nil {
		return err
	}
	_ = w.out.(*os.File).SetReadDeadline(time.Now().Add(5 * time.Second))
	var ack [1]byte
	if _, err := io.ReadFull(w.out, ack[:]); err != nil {
		return err
	}
	if ack[0] != 1 {
		return errors.New("overlay rejected the frame")
	}
	return nil
}
