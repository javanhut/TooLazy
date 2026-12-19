package mac

// #include "mac.h"
import "C"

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
	out := make([]C.char, 256<<10)
	if C.tl_read_pixels((*C.uchar)(&buf.Bytes()[0]), C.int(buf.Len()), &out[0], C.int(len(out))) == 0 {
		return nil, errors.New(C.GoString(&out[0]))
	}
	var lines []PixelText
	err := json.Unmarshal([]byte(C.GoString(&out[0])), &lines)
	return lines, err
}
