//go:build darwin

package surface

import (
	"fmt"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/nativehost"
)

func Open(area ink.Rect, scale float64, level int) (*Window, error) {
	return start(nativehost.Find(nativehost.Library), fmt.Sprint(area.X), fmt.Sprint(area.Y), fmt.Sprint(area.W), fmt.Sprint(area.H), fmt.Sprint(scale), fmt.Sprint(level))
}
