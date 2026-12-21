//go:build linux

package surface

import (
	"errors"
	"os"
	"toolazy/src/internal/ink"
)

func defaultHost() string { return "toolazy-overlay" }
func Backend() string {
	backend := os.Getenv("TOOLAZY_BACKEND")
	if backend == "" {
		if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("WAYLAND_SOCKET") != "" {
			backend = "wayland"
		} else if os.Getenv("DISPLAY") != "" {
			backend = "x11"
		}
	}
	return backend
}
func Open(_ ink.Rect, _ float64, _ int) (*Window, error) {
	backend := Backend()
	if backend != "x11" && backend != "wayland" {
		return nil, errors.New("select a Wayland or X11 display")
	}
	return start(backend)
}
