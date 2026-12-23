//go:build darwin

package main

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"toolazy/src/internal/control"
	"toolazy/src/internal/gesture"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
)

// TestCameraCommands turns the camera off at once, even while a task runs, and
// passes on anything else.
func TestCameraCommands(t *testing.T) {
	control := session.New(nil)
	said := make(chan string, 1)
	hand := &handSwitch{control: control, say: func(text string) { said <- text }}
	control.Local = hand.asked
	stopped := false
	hand.stop = func() { stopped = true }
	control.Add("a long task")
	control.Next()
	control.Say("Turn off the camera.")
	if !stopped || <-said != "The camera is off." || len(control.Notes()) != 0 {
		t.Error("still on, or passed to the model")
	}
	control.Add("turn on the camera app")
	if len(control.Waiting()) != 1 {
		t.Error("took a task for a command")
	}
}

// TestModelTurnsOffCamera ends only the camera, not the task or TooLazy.
func TestModelTurnsOffCamera(t *testing.T) {
	control := session.New(nil)
	control.Add("a long task")
	ctx, _, _ := control.Next()
	stopped := 0
	hand := &handSwitch{control: control, stop: func() { stopped++ }}
	for _, want := range []string{"The camera is off.", "already off"} {
		if got := hand.offForModel(); got.IsError || !strings.Contains(got.Text, want) {
			t.Errorf("got %+v, want %q", got, want)
		}
	}
	if stopped != 1 || hand.isOn() || ctx.Err() != nil {
		t.Errorf("stopped %d times, on: %v, task: %v", stopped, hand.isOn(), ctx.Err())
	}
}

// TestModelCannotTurnOnCamera has no tool for the camera but the one that turns it off.
func TestModelCannotTurnOnCamera(t *testing.T) {
	for _, definition := range tool.Definitions {
		if definition.Name != "camera_off" && strings.Contains(strings.ToLower(definition.Name+definition.Description), "camera") {
			t.Errorf("%s mentions the camera", definition.Name)
		}
	}
	if parsed, err := parseCommand([]string{"run", "x"}); err != nil || parsed.camera {
		t.Error("on without being asked for")
	}
	if _, err := parseCommand([]string{"mcp", "--camera"}); err == nil {
		t.Error("AI apps can start it with the camera")
	}
}

// TestCameraFromMenuBar refuses the camera to TooLazies without control by hand, and
// never has it remembered.
func TestCameraFromMenuBar(t *testing.T) {
	settings := startLive(t, control.MCP, "gemma")
	if settings.State().Camera != "" || settings.Do("camera_on") == nil || settings.Do("camera_off") == nil {
		t.Error("an AI app's TooLazy has a camera")
	}

	settings = startLive(t, control.Run, "gemma")
	started, ended, shown := make(chan bool, 4), make(chan bool, 4), []bool{}
	settings.byHand = &handSwitch{control: settings.session, changed: func(on bool) { shown = append(shown, on) },
		work: func(ctx context.Context, _ chan struct{}) error {
			started <- true
			<-ctx.Done()
			ended <- true
			return nil
		}}
	defer settings.byHand.off()
	before := settings.settings()
	if got := settings.State().Camera; got != control.Off {
		t.Fatalf("starts %q", got)
	}
	for range 2 { // asking again changes nothing
		if err := settings.Do("camera_on"); err != nil || settings.State().Camera != control.On {
			t.Fatalf("not on: %v", err)
		}
	}
	<-started
	if !reflect.DeepEqual(settings.settings(), before) {
		t.Error("the camera is in what's remembered")
	}
	for range 2 {
		if err := settings.Do("camera_off"); err != nil || settings.State().Camera != control.Off {
			t.Fatalf("not off: %v", err)
		}
	}
	<-ended
	if len(started) != 0 || !reflect.DeepEqual(shown, []bool{true, false}) {
		t.Errorf("started %d more times, and the menu was told %v", len(started), shown)
	}
}

// TestToolsByName switches tools at once while the camera is on, and leaves the words
// to the model while it's off.
func TestToolsByName(t *testing.T) {
	control := session.New(nil)
	hand := &handSwitch{control: control, pick: make(chan gesture.Tool, 1)}
	control.Local = hand.asked
	control.Add("eraser")
	if len(control.Waiting()) != 1 {
		t.Error("took it though the camera is off")
	}
	control.Clear()
	hand.stop = func() {}
	for said, want := range map[string]gesture.Tool{"Pen.": gesture.Pen, "use the pen": gesture.Pen, "Switch to the eraser, please": gesture.Eraser, "the pointer tool": gesture.Pointer} {
		control.Add("pen") // only the latest counts
		control.Add(said)
		if len(control.Waiting()) != 0 || len(hand.pick) != 1 || <-hand.pick != want {
			t.Errorf("%q didn't pick tool %d", said, want)
		}
	}
	for _, task := range []string{"buy a pen", "use the pen to sign this", "the pen is broken"} {
		control.Add(task)
	}
	if len(control.Waiting()) != 3 || len(hand.pick) != 0 {
		t.Errorf("took a task for a tool: %v", control.Waiting())
	}
}
