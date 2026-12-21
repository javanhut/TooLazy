package gesture

import "image"

// sureEnough is how certain a hand must be before it may move or click anything.
const sureEnough = 0.75

// Locate finds a hand in a camera picture that's clear enough to act on.
func (t *Tracker) Locate(img *image.RGBA) (Hand, bool) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	rgb := make([]byte, w*h*3)
	for y := range h {
		row := img.Pix[y*img.Stride:][:4*w]
		for x := range w {
			copy(rgb[3*(y*w+x):][:3], row[4*x:])
		}
	}
	hand, ok := t.Find(Picture{Width: w, Height: h, Pixels: rgb})
	return hand, ok && hand.Sure > sureEnough
}
