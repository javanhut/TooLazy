//go:build windows

package surface

import (
	"errors"
	"toolazy/src/internal/ink"
)

func defaultHost() string { return "toolazy-overlay.exe" }
func Open(_ ink.Rect, _ float64, _ int) (*Window, error) {
	return nil, errors.New("Windows window host is unavailable")
}
