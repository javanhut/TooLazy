//go:build darwin

package desktop

import (
	"encoding/hex"
	"strings"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/wire"
)

func drawingStyle(shape map[string]any) (mac.Style, error) {
	var style mac.Style
	for key, dest := range map[string]*string{"color": &style.Color, "fill": &style.Fill, "background": &style.Background} {
		if shape[key] == nil {
			continue
		}
		value, _ := shape[key].(string)
		if key == "background" && value == "transparent" {
			*dest = value
			continue
		}
		if len(value) != 7 || value[0] != '#' {
			return style, notice.Errorf("%s must be a #RRGGBB color.", key)
		}
		if _, err := hex.DecodeString(value[1:]); err != nil {
			return style, notice.Errorf("%s must be a #RRGGBB color.", key)
		}
		*dest = value
	}
	if shape["font"] != nil {
		style.Font, _ = shape["font"].(string)
		if len(style.Font) > 128 || strings.TrimSpace(style.Font) == "" || strings.ContainsRune(style.Font, 0) {
			return style, notice.Errorf("Choose a font name up to 128 bytes long.")
		}
	}
	if shape["font_size"] != nil {
		n, ok := wire.Number(shape["font_size"])
		if !ok || n < 6 || n > 200 {
			return style, notice.Errorf("font_size must be 6 to 200 points.")
		}
		style.FontSize = n
	}
	if shape["stroke_width"] != nil {
		n, ok := wire.Number(shape["stroke_width"])
		if !ok || n < 0.5 || n > 64 {
			return style, notice.Errorf("stroke_width must be 0.5 to 64 points.")
		}
		style.StrokeWidth = n
	}
	return style, nil
}
