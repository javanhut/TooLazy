package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsc.io/qr"
)

type fakeWindow struct {
	side   int
	detail string
	shown  bool
}

func (f *fakeWindow) show(_, detail string, rgba []byte, side int) {
	f.detail, f.side, f.shown = detail, side, len(rgba) == side*side*4
}
func (f *fakeWindow) open() bool { return f.shown }
func (f *fakeWindow) close()     { f.shown = false }

func sockets(t *testing.T) string {
	t.Helper()
	folder, err := os.MkdirTemp("", "tl") // short, because a socket's path has to be
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	return folder
}

const unpair = `{"remote":{"do":"unpair"}}`

func TestCodeIsShownWhileItWorks(t *testing.T) {
	socket, asked := fake(t, sockets(t), "1.sock", `{"state":{"pid":1}}`)
	shown := &fakeWindow{}
	code := pairing{window: shown}
	const link = "toolazy://pair?s=secret"
	showing := func(usable bool) []state {
		return []state{{socket: socket, Remote: &remote{On: true, Pairing: usable}}}
	}

	if err := code.show(socket, link); err != nil || !shown.shown {
		t.Fatal("no code", err)
	}
	if strings.Contains(shown.detail, "secret") {
		t.Error("the window says the secret in words, which programs can read")
	}
	if code.check(showing(true)); !shown.shown {
		t.Error("closed too early")
	}
	if code.check(showing(false)); shown.shown { // used, too old, or turned off
		t.Error("still shown once it doesn't work")
	}
	if *asked != "" {
		t.Errorf("asked %s", *asked)
	}

	code.show(socket, link)
	if code.check(nil); shown.shown {
		t.Error("still shown after TooLazy quit")
	}

	code.show(socket, link)
	shown.close() // by the person
	if code.check(showing(true)); *asked != unpair {
		t.Errorf("the code still works after it's closed: asked %q", *asked)
	}
	*asked = ""
	if code.check(showing(true)); *asked != "" {
		t.Error("ended it twice, which may end the next one")
	}
}

func TestNoCode(t *testing.T) {
	socket, asked := fake(t, sockets(t), "1.sock", `{"state":{"pid":1}}`)
	shown := &fakeWindow{}
	code := pairing{window: shown}
	if err := code.show(socket, ""); err == nil || shown.shown || *asked != unpair {
		t.Errorf("showed something: %v, asked %q", err, *asked)
	}
}

func TestDraw(t *testing.T) {
	const link = "toolazy://pair?v=1&s=0123456789abcdef"
	rgba, side, err := draw(link)
	code, _ := qr.Encode(link, qr.L)
	if err != nil || side != (code.Size+8)*10 {
		t.Fatal(side, err)
	}
	for y := range side {
		for x := range side {
			want := byte(255)
			if code.Black(x/10-4, y/10-4) {
				want = 0
			}
			if at := (y*side + x) * 4; rgba[at] != want || rgba[at+3] != 255 {
				t.Fatalf("wrong at %d,%d", x, y)
			}
		}
	}
}

func TestStopEverything(t *testing.T) {
	folder := sockets(t)
	_, one := fake(t, folder, "1.sock", `{"state":{"pid":1,"mode":"mcp"}}`)
	_, two := fake(t, folder, "2.sock", `{"state":{"pid":2,"mode":"run"}}`)
	all := []state{
		{socket: filepath.Join(folder, "gone.sock")}, // mustn't keep the others going
		{socket: filepath.Join(folder, "1.sock")},
		{socket: filepath.Join(folder, "2.sock")},
	}
	if err := stopAll(all); err == nil {
		t.Error("doesn't say that one didn't answer")
	}
	if *one != `{"do":"stop"}` || *two != `{"do":"stop"}` {
		t.Errorf("asked %q and %q", *one, *two)
	}
	path, asked := fakeAll(t, folder, "3.sock")
	if err := stopAll([]state{{socket: path, Remote: &remote{On: true}}}); err != nil {
		t.Error(err)
	}
	got := asked()
	if len(got) != 2 || !strings.Contains(strings.Join(got, " "), `{"do":"stop"}`) || !strings.Contains(strings.Join(got, " "), `{"remote":{"do":"off"}}`) {
		t.Errorf("asked %q", got)
	}
}
