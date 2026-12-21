// Package gesture finds a hand in camera pictures and reads what it does, all on
// this computer. The two networks are MediaPipe's, as converted for OpenCV Zoo
// (Apache License 2.0, see models/).
package gesture

import (
	_ "embed"
	"math"
	"slices"

	"toolazy/src/internal/gesture/nn"
)

//go:embed models/palm.onnx
var palmModel []byte

//go:embed models/hand.onnx
var handModel []byte

// Picture is a camera frame: red, green and blue bytes, from the top left.
type Picture struct {
	Width, Height int
	Pixels        []byte
}

// Joint is a place on the hand, by MediaPipe's numbers.
type Joint int

const (
	Wrist     Joint = 0
	ThumbTip  Joint = 4
	IndexBase Joint = 5
	IndexTip  Joint = 8
	MidBase   Joint = 9
	RingBase  Joint = 13
	LittleEnd Joint = 17 // the base of the little finger
	joints          = 21
)

// Spot is a joint's position. In a picture x and y are in pixels.
type Spot struct{ X, Y, Z float64 }

func (a Spot) to(b Spot) float64 {
	return math.Sqrt((a.X-b.X)*(a.X-b.X) + (a.Y-b.Y)*(a.Y-b.Y) + (a.Z-b.Z)*(a.Z-b.Z))
}

// Hand is a hand in a picture.
type Hand struct {
	Joints [joints]Spot // in the picture
	Shape  [joints]Spot // in meters around the hand's middle, whatever its distance
	Sure   float64      // 0 to 1
}

// Tracker finds a hand, and follows it from one picture to the next.
type Tracker struct {
	palm, hand *nn.Model
	anchors    [][2]float64
	near       *region // where the hand was in the last picture
}

// NewTracker loads the networks.
func NewTracker() (*Tracker, error) {
	palm, err := nn.Load(palmModel)
	if err != nil {
		return nil, err
	}
	hand, err := nn.Load(handModel)
	if err != nil {
		return nil, err
	}
	return &Tracker{palm: palm, hand: hand, anchors: anchors()}, nil
}

const (
	palmSide, handSide = 192, 224
	palmNumbers        = 18 // per anchor: a box and seven points
	surePalm, sureHand = 0.5, 0.5
)

// anchors are the places the palm network measures from, as parts of its picture.
func anchors() (all [][2]float64) {
	for _, grid := range []struct{ side, each int }{{palmSide / 8, 2}, {palmSide / 16, 6}} {
		for y := range grid.side {
			for x := range grid.side {
				for range grid.each {
					all = append(all, [2]float64{(float64(x) + 0.5) / float64(grid.side), (float64(y) + 0.5) / float64(grid.side)})
				}
			}
		}
	}
	return all
}

// region is a turned square of the picture. At angle 0, up in it is up.
type region struct{ x, y, side, angle float64 }

// at is where a place in the region is in the picture. u and v go from 0 to 1.
func (r region) at(u, v float64) (x, y float64) {
	sin, cos := math.Sincos(r.angle)
	u, v = (u-0.5)*r.side, (v-0.5)*r.side
	return r.x + u*cos - v*sin, r.y + u*sin + v*cos
}

// upright is the angle at which the line from one place to another points up.
func upright(from, to Spot) float64 {
	angle := math.Pi/2 - math.Atan2(from.Y-to.Y, to.X-from.X)
	return angle - 2*math.Pi*math.Floor((angle+math.Pi)/(2*math.Pi))
}

// Find returns the hand in a picture. If there are more it stays with one.
func (t *Tracker) Find(picture Picture) (Hand, bool) {
	if len(picture.Pixels) != picture.Width*picture.Height*3 || len(picture.Pixels) == 0 {
		t.near = nil
		return Hand{}, false
	}
	if t.near != nil {
		if hand, ok := t.read(picture, *t.near); ok {
			return hand, true
		}
	}
	palm, ok := t.findPalm(picture)
	if !ok {
		return Hand{}, false
	}
	return t.read(picture, palm)
}

// Forget starts afresh, such as after a break.
func (t *Tracker) Forget() { t.near = nil }

// findPalm looks for the clearest palm, and returns the area its hand is in.
func (t *Tracker) findPalm(picture Picture) (region, bool) {
	// The whole picture in a square, with bars beside or above and below it.
	whole := region{x: float64(picture.Width) / 2, y: float64(picture.Height) / 2, side: float64(max(picture.Width, picture.Height))}
	sample(t.palm.Input(), palmSide, picture, whole)
	results := t.palm.Run()
	numbers, scores := results[0], results[1]
	best := 0
	for i, score := range scores {
		if score > scores[best] {
			best = i
		}
	}
	if sigmoid(float64(scores[best])) < surePalm {
		return region{}, false
	}
	box := func(i int) (left, top, right, bottom float64) {
		n, anchor := numbers[i*palmNumbers:], t.anchors[i]
		x, y := float64(n[0])/palmSide+anchor[0], float64(n[1])/palmSide+anchor[1]
		w, h := float64(n[2])/palmSide, float64(n[3])/palmSide
		return x - w/2, y - h/2, x + w/2, y + h/2
	}
	// Neighbors see the same palm. Their average is steadier than the best alone.
	var total, left, top, right, bottom float64
	var wrist, middle Spot
	l, u, r, b := box(best)
	for i, score := range scores {
		weight := sigmoid(float64(score))
		if weight < surePalm {
			continue
		}
		l2, u2, r2, b2 := box(i)
		shared := max(0, min(r, r2)-max(l, l2)) * max(0, min(b, b2)-max(u, u2))
		if shared/((r-l)*(b-u)+(r2-l2)*(b2-u2)-shared) < 0.3 {
			continue
		}
		n, anchor := numbers[i*palmNumbers:], t.anchors[i]
		total += weight
		left, top, right, bottom = left+weight*l2, top+weight*u2, right+weight*r2, bottom+weight*b2
		wrist.X += weight * (float64(n[4])/palmSide + anchor[0])
		wrist.Y += weight * (float64(n[5])/palmSide + anchor[1])
		middle.X += weight * (float64(n[8])/palmSide + anchor[0]) // the third point
		middle.Y += weight * (float64(n[9])/palmSide + anchor[1])
	}
	x, y := whole.at((left+right)/2/total, (top+bottom)/2/total)
	side := max(right-left, bottom-top) / total * whole.side
	// The fingers are above the palm.
	return region{x, y, side, upright(wrist, middle)}.grown(0.5, 2.6), true
}

// grown moves a region up by a part of its side, and then scales it.
func (r region) grown(up, scale float64) region {
	r.x, r.y = r.at(0.5, 0.5-up)
	r.side *= scale
	return r
}

// read finds the joints of the hand in a region.
func (t *Tracker) read(picture Picture, where region) (Hand, bool) {
	t.near = nil
	sample(t.hand.Input(), handSide, picture, where)
	results := t.hand.Run()
	hand := Hand{Sure: float64(results[1][0])}
	if !(hand.Sure >= sureHand) {
		return Hand{}, false
	}
	sin, cos := math.Sincos(where.angle)
	for i := range hand.Joints {
		place, shape := results[0][3*i:], results[3][3*i:]
		x, y := where.at(float64(place[0])/handSide, float64(place[1])/handSide)
		hand.Joints[i] = Spot{x, y, float64(place[2]) / handSide * where.side}
		u, v := float64(shape[0]), float64(shape[1])
		hand.Shape[i] = Spot{u*cos - v*sin, u*sin + v*cos, float64(shape[2])}
	}
	next := around(hand.Joints)
	if next.side < 8 || next.x < 0 || next.y < 0 || next.x > float64(picture.Width) || next.y > float64(picture.Height) {
		return Hand{}, false
	}
	t.near = &next
	return hand, true
}

// around is where to look for a hand in the next picture. It goes by the palm and
// the lower finger joints, which move less than the tips.
func around(joint [joints]Spot) region {
	index, middle, ring := joint[6], joint[10], joint[14]
	knuckles := Spot{X: ((index.X+ring.X)/2 + middle.X) / 2, Y: ((index.Y+ring.Y)/2 + middle.Y) / 2}
	angle := upright(joint[Wrist], knuckles)
	sin, cos := math.Sincos(angle)
	var us, vs []float64
	for _, i := range []Joint{0, 1, 2, 3, 5, 6, 9, 10, 13, 14, 17, 18} {
		us = append(us, joint[i].X*cos+joint[i].Y*sin)
		vs = append(vs, joint[i].Y*cos-joint[i].X*sin)
	}
	u, v := (slices.Min(us)+slices.Max(us))/2, (slices.Min(vs)+slices.Max(vs))/2
	side := max(slices.Max(us)-slices.Min(us), slices.Max(vs)-slices.Min(vs))
	return region{u*cos - v*sin, u*sin + v*cos, side, angle}.grown(0.1, 2)
}

// sample copies a region of the picture into a square, from 0 to 1 per color,
// smoothly. Outside the picture is black.
func sample(into []float32, side int, picture Picture, from region) {
	sin, cos := math.Sincos(from.angle)
	step := from.side / float64(side)
	// When shrinking a lot, a few places per pixel keep thin fingers whole.
	fine := min(max(int(step+0.5), 1), 4)
	part := float32(1) / float32(fine*fine) / 255
	w, h, pixels := picture.Width, picture.Height, picture.Pixels
	clear(into)
	for j := range side * fine {
		v := (float64(j)+0.5)/float64(fine)*step - from.side/2
		for i := range side * fine {
			u := (float64(i)+0.5)/float64(fine)*step - from.side/2
			x, y := from.x+u*cos-v*sin-0.5, from.y+u*sin+v*cos-0.5
			left, top := math.Floor(x), math.Floor(y)
			if !(left >= -1 && top >= -1 && left < float64(w) && top < float64(h)) {
				continue
			}
			to := into[(j/fine*side+i/fine)*3:][:3]
			across, down := float32(x-left), float32(y-top)
			for _, corner := range [4]struct {
				x, y  int
				share float32
			}{
				{int(left), int(top), (1 - across) * (1 - down)}, {int(left) + 1, int(top), across * (1 - down)},
				{int(left), int(top) + 1, (1 - across) * down}, {int(left) + 1, int(top) + 1, across * down},
			} {
				if corner.x < 0 || corner.y < 0 || corner.x >= w || corner.y >= h {
					continue
				}
				color := pixels[(corner.y*w+corner.x)*3:][:3]
				share := corner.share * part
				to[0] += share * float32(color[0])
				to[1] += share * float32(color[1])
				to[2] += share * float32(color[2])
			}
		}
	}
}

func sigmoid(x float64) float64 { return 1 / (1 + math.Exp(-x)) }
