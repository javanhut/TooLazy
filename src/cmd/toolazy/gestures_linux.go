package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/surface"
)

func target(ink.Point) ink.Rect { return ink.Rect{} }
func openPointer(ctx context.Context, area ink.Rect) (func(ink.Point, bool) error, func(), error) {
	cmd := exec.CommandContext(ctx, surface.HostPath(), "pointer-"+surface.Backend())
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, nil, err
	}
	closeHost := func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }
	ack := func() error {
		_ = out.(*os.File).SetReadDeadline(time.Now().Add(3 * time.Second))
		var b [1]byte
		if _, err := io.ReadFull(out, b[:]); err != nil || b[0] != 1 {
			return fmt.Errorf("pointer host unavailable, try --preview")
		}
		return nil
	}
	if err = ack(); err != nil {
		closeHost()
		return nil, nil, err
	}
	return func(p ink.Point, click bool) error {
		request := [5]uint32{uint32(p.X), uint32(p.Y), uint32(area.W), uint32(area.H), 0}
		if click {
			request[4] = 1
		}
		if err := binary.Write(in, binary.LittleEndian, request); err != nil {
			return err
		}
		return ack()
	}, closeHost, nil
}
