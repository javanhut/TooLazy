package mac

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// What has to run on the main thread is done here, because tests run elsewhere
// and nothing is serving the main thread while they do.
var (
	picture, offset *image.RGBA
	drawn           *image.RGBA
	widgets         = map[Mood]*image.RGBA{}
	widgetLater     *image.RGBA
)

// Without this, Go may move TestMain to another thread, and drawing then waits
// forever for a main thread that nobody is serving.
func init() { runtime.LockOSThread() }

func TestMain(m *testing.M) {
	marks := []Mark{{Circle, Rect{100, 100, 80, 40}, "Press here"}, {Arrow, Rect{X: 380, Y: 280}, ""}}
	picture = RenderOverlay(marks, true, 400, 300)
	offset = RenderOverlay(nil, false, 400, 300)
	drawn = RenderOverlay([]Mark{{Box, Rect{100, 100, 80, 40}, ""}, {Line, Rect{X: 300, Y: 200, W: -50, H: 50}, ""}}, false, 400, 300)
	for mood := Asleep; mood <= Paused; mood++ {
		widgets[mood] = RenderWidget(widgetIn(mood), 1.3, 480, 520)
	}
	widgetLater = RenderWidget(widgetIn(Asleep), 2.9, 480, 520)
	os.Exit(m.Run())
}

func widgetIn(mood Mood) Widget {
	return Widget{Mood: mood, Microphone: mood == Listening, Working: mood != Asleep && mood != Listening, Paused: mood == Paused, Level: 0.6}
}

// TestWidget checks what can be told apart by looking at it: the moods, whether the
// microphone is on, and that it moves.
func TestWidget(t *testing.T) {
	if directory := os.Getenv("TOOLAZY_PICTURES"); directory != "" {
		for mood, picture := range widgets {
			file, err := os.Create(filepath.Join(directory, fmt.Sprintf("widget-%d.png", mood)))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(file, picture)
			file.Close()
		}
	}
	for mood, picture := range widgets {
		if picture == nil {
			t.Fatalf("mood %d wasn't drawn", mood)
		}
		for other, another := range widgets {
			if mood < other && bytes.Equal(picture.Pix, another.Pix) {
				t.Errorf("moods %d and %d look the same", mood, other)
			}
		}
		if picture.RGBAAt(2, 2).A != 0 {
			t.Errorf("mood %d covers the corner, which would catch clicks", mood)
		}
	}
	if bytes.Equal(widgets[Asleep].Pix, widgetLater.Pix) {
		t.Error("it doesn't move")
	}
	red := func(picture *image.RGBA) (count int) {
		for y := 4 * 100; y < 520; y++ {
			for x := range 480 {
				if at := picture.RGBAAt(x, y); at.R > 200 && at.G < 80 && at.B < 90 {
					count++
				}
			}
		}
		return count
	}
	if on, off := red(widgets[Listening]), red(widgets[Asleep]); on < 2000 || off != 0 {
		t.Errorf("the microphone button has %d red pixels when on and %d when off", on, off)
	}
}

func TestOfflinePlayback(t *testing.T) {
	if !StartOfflineAudio() {
		t.Skip("macOS can't render audio offline here")
	}
	defer StopAudio()
	tone := make([]int16, AudioRate/2)
	for index := range tone {
		tone[index] = int16(8000 * math.Sin(float64(index)*2*math.Pi*440/AudioRate))
	}
	loudest := func(samples []int16) (most int16) {
		for _, sample := range samples {
			most = max(most, sample)
		}
		return most
	}
	Play(tone)
	if _, queued := Playback(); queued != int64(len(tone)) {
		t.Errorf("queued %d samples", queued)
	}
	if got := loudest(RenderAudio(AudioRate / 4)); got < 7000 || got > 9000 {
		t.Errorf("a tone of 8000 came out as %d", got)
	}
	// Being interrupted has to silence what's queued at once.
	Flush()
	RenderAudio(512)
	if got := loudest(RenderAudio(AudioRate / 4)); got != 0 {
		t.Errorf("went on playing at %d after being silenced", got)
	}
	if played, queued := Playback(); played != 0 || queued != 0 {
		t.Errorf("remembers %d of %d samples", played, queued)
	}
	Play(tone)
	if got := loudest(RenderAudio(AudioRate / 4)); got < 7000 {
		t.Errorf("can't play again after being silenced: %d", got)
	}
}

func TestOverlayDrawsWhereTold(t *testing.T) {
	if picture == nil || offset == nil {
		t.Fatal("nothing was drawn")
	}
	orange := func(x, y int) bool {
		at := picture.RGBAAt(x, y)
		return at.A > 200 && at.R > 200 && at.B < 120
	}
	// The ring is 10 points outside the element, whose middle stays clear.
	for _, point := range []image.Point{{140, 90}, {140, 150}, {90, 120}, {190, 120}} {
		if !orange(point.X, point.Y) {
			t.Errorf("no ring at %v: %v", point, picture.RGBAAt(point.X, point.Y))
		}
	}
	if picture.RGBAAt(140, 120).A != 0 {
		t.Error("the ring covers the element")
	}
	for _, point := range []image.Point{{100, 90}, {190, 140}, {275, 225}} {
		if at := drawn.RGBAAt(point.X, point.Y); at.A < 200 || at.R < 200 || at.B > 120 {
			t.Errorf("no box or line at %v: %v", point, at)
		}
	}
	// Near the corner, the arrow's tail flips to stay on the screen.
	if !orange(345, 245) {
		t.Error("no arrow pointing at the corner")
	}
	for _, value := range offset.Pix {
		if value != 0 {
			t.Fatal("drew something though there is nothing to show")
		}
	}
}

func TestDisplays(t *testing.T) {
	displays := Displays()
	if len(displays) == 0 {
		t.Skip("no display is on")
	}
	for index, display := range displays {
		if display.Main != (index == 0) || display.Bounds.Empty() || display.Scale < 1 {
			t.Errorf("display %d: %+v", index+1, display)
		}
	}
	if main := displays[0].Bounds; main.X != 0 || main.Y != 0 {
		t.Errorf("the main display is at %v", main)
	}
}

func TestStoppingWithoutAWatchIsHarmless(t *testing.T) {
	StopUser()
	if UserStopped() || Watching() {
		t.Error("claims to be watching")
	}
	if UserIdle() < time.Minute {
		t.Error("claims to have seen the person")
	}
}
