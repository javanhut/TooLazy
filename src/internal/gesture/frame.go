package gesture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
)

// ReadFrame accepts exactly one framed host image. Validate size before
// allocating including the dimensions inside compressed frames.
func ReadFrame(r io.Reader) (*image.RGBA, error) {
	var fields [4]uint32
	if err := binary.Read(r, binary.LittleEndian, &fields); err != nil {
		return nil, err
	}
	w, h, format, size := int(fields[0]), int(fields[1]), fields[2], int(fields[3])
	invalid := errors.New("invalid camera frame")
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 || w*h > 9000000 || size <= 0 || size > 32<<20 || format > 2 {
		return nil, invalid
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	switch format {
	case 0:
		if size != 3*w*h {
			return nil, invalid
		}
		for i := 0; i < w*h; i++ {
			copy(img.Pix[4*i:4*i+3], buf[i*3:])
			img.Pix[4*i+3] = 255
		}
	case 1:
		if w%2 != 0 || size != 2*w*h {
			return nil, invalid
		}
		for i := 0; i < size; i += 4 {
			for j := range 2 {
				off := 2*i + 4*j
				img.Pix[off], img.Pix[off+1], img.Pix[off+2] = color.YCbCrToRGB(buf[i+2*j], buf[i+1], buf[i+3])
				img.Pix[off+3] = 255
			}
		}
	case 2:
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(buf))
		if err != nil || cfg.Width != w || cfg.Height != h {
			return nil, invalid
		}
		src, err := jpeg.Decode(bytes.NewReader(buf))
		if err != nil {
			return nil, err
		}
		draw.Draw(img, img.Bounds(), src, image.Point{}, draw.Src)
	}
	return img, nil
}
