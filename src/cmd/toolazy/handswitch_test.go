//go:build darwin

package main

import (
	"strings"
	"testing"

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

// TestModelCannotTurnOnCamera keeps the camera out of every tool.
func TestModelCannotTurnOnCamera(t *testing.T) {
	for _, definition := range tool.Definitions {
		if strings.Contains(strings.ToLower(definition.Name+definition.Description), "camera") {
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
