package gesture

import (
	"image"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestPhotos compares with MediaPipe's own results for its test photos. Set
// TOOLAZY_TEST_HANDS to a folder with them (see docs/GESTURES.md).
func TestPhotos(t *testing.T) {
	folder := os.Getenv("TOOLAZY_TEST_HANDS")
	if folder == "" {
		t.Skip("set TOOLAZY_TEST_HANDS to a folder with MediaPipe's photos")
	}
	coordinate := regexp.MustCompile(`([xy]): ([-0-9.e]+)`)
	for name, points := range map[string]bool{"pointing_up": true, "fist": false, "victory": false, "thumb_up": false} {
		file, err := os.Open(filepath.Join(folder, name+".jpg"))
		if err != nil {
			t.Fatal(err)
		}
		photo, err := jpeg.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		picture := image.NewRGBA(photo.Bounds())
		draw.Draw(picture, picture.Bounds(), photo, photo.Bounds().Min, draw.Src)
		expected, err := os.ReadFile(filepath.Join(folder, name+"_landmarks.pbtxt"))
		if err != nil {
			t.Fatal(err)
		}
		tracker, err := NewTracker()
		if err != nil {
			t.Fatal(err)
		}
		w, h := picture.Rect.Dx(), picture.Rect.Dy()
		found := coordinate.FindAllStringSubmatch(string(expected), -1)
		for _, how := range []string{"found", "tracked"} {
			hand, ok := tracker.Locate(picture)
			if !ok {
				t.Fatalf("%s: no hand %s", name, how)
			}
			worst := 0.0
			for i, joint := range hand.Joints {
				x, _ := strconv.ParseFloat(found[2*i][2], 64)
				y, _ := strconv.ParseFloat(found[2*i+1][2], 64)
				worst = max(worst, math.Hypot(x*float64(w)-joint.X, y*float64(h)-joint.Y))
			}
			if worst /= hand.Joints[Wrist].to(hand.Joints[MidBase]); worst > 0.2 {
				t.Errorf("%s, %s: a joint is off by %.2f palm lengths", name, how, worst)
			}
			var c Controller
			if got := c.Update(hand, w, h, time.Unix(1, 0)).Visible; got != points {
				t.Errorf("%s, %s: pointing is %v", name, how, got)
			}
		}
	}
}

func TestNoHand(t *testing.T) {
	tracker, err := NewTracker()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tracker.Locate(image.NewRGBA(image.Rect(0, 0, 640, 480))); ok {
		t.Error("a hand in the dark")
	}
	if _, ok := tracker.Find(Picture{Width: 640, Height: 480, Pixels: []byte(strings.Repeat("x", 9))}); ok {
		t.Error("a hand in a broken picture")
	}
}

func BenchmarkLocate(b *testing.B) {
	tracker, err := NewTracker()
	if err != nil {
		b.Fatal(err)
	}
	picture := Picture{Width: 640, Height: 480, Pixels: make([]byte, 640*480*3)}
	b.Run("find", func(b *testing.B) {
		for range b.N {
			tracker.findPalm(picture)
		}
	})
	b.Run("track", func(b *testing.B) {
		for range b.N {
			tracker.read(picture, region{320, 240, 300, 0.2})
		}
	})
}
