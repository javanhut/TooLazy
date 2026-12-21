package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sync/atomic"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/mcp"
	"toolazy/src/internal/surface"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

// runInk owns one live drawing for the lifetime of stdin.
func runInk(area ink.Rect, scale float64, serve bool) {
	w, err := surface.Open(area, scale, -1)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer w.Close()
	if area.Empty() {
		area = ink.Rect{W: float64(w.Width) / scale, H: float64(w.Height) / scale}
	}
	paper := &surface.Paper{Canvas: ink.New(area, scale), Window: w}
	var stopped atomic.Bool
	scene := ink.Scene{Host: paper, Bounds: area, Space: ink.Rect{W: area.W, H: area.H}, Check: func() error {
		if stopped.Load() {
			return fmt.Errorf("drawing cancelled")
		}
		return paper.Err
	}}
	call := func(_ string, args map[string]any) tool.Result {
		r, e := scene.Apply(args)
		if e == nil {
			e = paper.Err
		}
		if e != nil {
			return tool.Result{Text: e.Error(), IsError: true}
		}
		return r
	}
	about := fmt.Sprintf("Persistent overlay, %.0f by %.0f logical units. The origin is the top left. Use ink to add and erase strokes.", area.W, area.H)
	if serve {
		mcp.Server{InkOnly: true, Instructions: about, Call: call, Begin: func() { stopped.Store(false) }, Cancel: func() { stopped.Store(true) }}.Run(os.Stdin, os.Stdout)
		return
	}
	fmt.Fprintln(os.Stderr, about)
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(nil, 4<<20)
	enc := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		raw, err := wire.Decode(scanner.Bytes())
		args, ok := raw.(map[string]any)
		if err != nil || !ok {
			enc.Encode(tool.Result{IsError: true, Text: "Expected a JSON object."})
			continue
		}
		if enc.Encode(call("ink", args)) != nil {
			return
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}
