//go:build darwin

package desktop

import (
	"toolazy/src/internal/ink"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/tool"
)

type inking map[mac.Display]*ink.Scene

func (d *Desktop) Ink(args map[string]any) (tool.Result, error) {
	if err := d.prepare(); err != nil {
		return tool.Result{}, err
	}
	display := d.screen.Display
	if d.ink == nil {
		d.ink = inking{}
	}
	s := d.ink[display]
	if s == nil {
		s = &ink.Scene{Bounds: display.Bounds, Host: d.host, Check: d.session.Check}
		d.ink[display] = s
	}
	s.Space = d.modelSpace()
	result, err := s.Apply(args)
	if clear, _ := args["clear"].(bool); clear && err == nil && d.Cleared != nil {
		d.Cleared()
	}
	if err == nil {
		if h, ok := d.host.(interface{ InkError() error }); ok {
			err = h.InkError()
		}
	}
	return result, err
}
