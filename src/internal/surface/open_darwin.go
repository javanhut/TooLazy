//go:build darwin

package surface

import (
	"fmt"
	"os"
	"path/filepath"
	"toolazy/src/internal/ink"
)

func hostDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "TooLazy", "Host")
}
func defaultHost() string { return filepath.Join(hostDir(), "toolazy-overlay") }
func Open(area ink.Rect, scale float64, level int) (*Window, error) {
	return start(filepath.Join(hostDir(), "TooLazyUI-v1.dylib"), fmt.Sprint(area.X), fmt.Sprint(area.Y), fmt.Sprint(area.W), fmt.Sprint(area.H), fmt.Sprint(scale), fmt.Sprint(level))
}
