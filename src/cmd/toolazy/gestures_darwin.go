package main

import (
	"context"
	"errors"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/mac"
)

func openPointer(_ context.Context, _ ink.Rect) (func(ink.Point, bool) error, func(), error) {
	if !mac.CanUseAccessibility() {
		mac.RequestAccessibility()
		return nil, nil, errors.New("allow Accessibility and retry, or use --preview")
	}
	mac.SetTimeout(.08)
	return func(p ink.Point, click bool) error {
		mac.MoveMouse(p)
		if click {
			mac.MouseDown(p, false, 1)
			mac.MouseUp(p, false, 1)
		}
		return nil
	}, func() {}, nil
}
func target(p ink.Point) ink.Rect {
	if !mac.CanUseAccessibility() {
		return ink.Rect{}
	}
	e := mac.HitTest(p)
	if e == 0 {
		return ink.Rect{}
	}
	defer e.Release()
	r, ok := e.Frame()
	if ok && r.Contains(p) && r.W < 600 && r.H < 350 {
		return r
	}
	return ink.Rect{}
}
