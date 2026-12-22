// Command remotetest is remote access without a Mac behind it, for testing the Android
// app. It listens on this computer only, and says yes to whatever a person would click.
// It takes pair, message TEXT, remove and off on stdin, and prints what happens.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"sync"
	"time"

	"toolazy/src/internal/remote"
)

type memory struct {
	mu    sync.Mutex
	value string
}

func (m *memory) Exists() bool          { m.mu.Lock(); defer m.mu.Unlock(); return m.value != "" }
func (m *memory) Read() (string, error) { m.mu.Lock(); defer m.mu.Unlock(); return m.value, nil }
func (m *memory) Save(value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.value = value
	return nil
}

var printing sync.Mutex

func say(format string, args ...any) {
	printing.Lock()
	defer printing.Unlock()
	fmt.Printf(format+"\n", args...)
}

type owner struct{ server *remote.Server }

func (o *owner) Say(text string) {
	say("SAID %s", text)
	// Not at once, as with a real model.
	go func() {
		o.server.Show(remote.State{Activity: "Thinking", Task: text})
		time.Sleep(200 * time.Millisecond)
		if strings.HasPrefix(text, "ask") {
			o.ask()
		}
		o.server.Message(remote.FromTooLazy, "Done: "+text)
		o.server.Show(remote.State{Activity: "Idle"})
	}()
}

func (o *owner) ask() {
	question := o.server.Ask("Allow the AI to click [3] Button “Send”?", "In Mail, window “Résumé”. It sends something.", 45*time.Second)
	defer question.Close()
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if allow, ok := question.Answered(); ok {
			say("ANSWER %v", allow)
			return
		}
	}
	say("ANSWER none")
}

func (o *owner) Stop()        { say("STOP") }
func (o *owner) Pause()       { say("PAUSE"); o.server.Show(remote.State{Activity: "Paused", Paused: true}) }
func (o *owner) Resume()      { say("RESUME"); o.server.Show(remote.State{Activity: "Idle"}) }
func (o *owner) StopAway()    { say("STOPAWAY") }
func (o *owner) Locked() bool { return false }
func (o *owner) Tell(string)  {}

func (o *owner) Listening(on bool) { say("LISTENING %v", on) }

func (o *owner) Confirm(title, detail string) bool {
	say("CONFIRM %s", strings.ReplaceAll(title+" "+detail, "\n", " "))
	return true
}

func (o *owner) Look() ([]byte, error) {
	picture := image.NewRGBA(image.Rect(0, 0, 1280, 800))
	for index := range picture.Pix {
		picture.Pix[index] = 255
	}
	for x := 200; x < 1000; x++ {
		for y := 150; y < 600; y++ {
			picture.Set(x, y, color.RGBA{40, 110, 120, 255})
		}
	}
	var data bytes.Buffer
	err := jpeg.Encode(&data, picture, nil)
	return data.Bytes(), err
}

func main() {
	port := flag.Int("port", 0, "where to listen on 127.0.0.1")
	flag.Parse()
	o := &owner{}
	o.server = remote.New(&memory{}, o, *port)
	if err := o.server.TurnOn("127.0.0.1"); err != nil {
		say("ERROR %v", err)
		os.Exit(1)
	}
	for o.server.Status().Address == "" {
		time.Sleep(10 * time.Millisecond)
	}
	o.server.Show(remote.State{Activity: "Idle"})
	say("READY %s", o.server.Status().Address)
	orders := bufio.NewScanner(os.Stdin)
	for orders.Scan() {
		word, rest, _ := strings.Cut(orders.Text(), " ")
		var err error
		switch word {
		case "pair":
			var link string
			if link, err = o.server.Pair(); err == nil {
				say("LINK %s", link)
			}
		case "message":
			o.server.Message(remote.FromTooLazy, rest)
		case "remove":
			for _, one := range o.server.Status().Phones {
				err = o.server.Revoke(one.ID)
			}
			say("REMOVED")
		case "off":
			err = o.server.TurnOff()
		}
		if err != nil {
			say("ERROR %v", err)
		}
	}
}
