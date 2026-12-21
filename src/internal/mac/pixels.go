//go:build darwin

package mac

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
)

// PixelText locates a line by its center in normalized, top-left coordinates.
type PixelText struct {
	Text string
	X, Y float64
}

func ReadPixels(frame image.Image) ([]PixelText, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, frame); err != nil {
		return nil, err
	}
	out := make([]byte, 256<<10)
	if nativeReadPixels((*byte)(&buf.Bytes()[0]), int32(buf.Len()), &out[0], int32(len(out))) == 0 {
		return nil, errors.New(fromHost(&out[0]))
	}
	var lines []PixelText
	err := json.Unmarshal([]byte(fromHost(&out[0])), &lines)
	return lines, err
}
