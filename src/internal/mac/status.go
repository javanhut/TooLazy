package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

import "unsafe"

// Command is something the person chose in the menu bar.
type Command int

const (
	NoCommand    Command = C.TL_COMMAND_NONE
	PauseCommand Command = C.TL_COMMAND_PAUSE
	ResumeChosen Command = C.TL_COMMAND_RESUME
	StopCommand  Command = C.TL_COMMAND_STOP
	AddCommand   Command = C.TL_COMMAND_ADD
	ClearCommand Command = C.TL_COMMAND_CLEAR
	// MicrophoneCommand turns listening on or off.
	MicrophoneCommand Command = C.TL_COMMAND_MICROPHONE
	// SayCommand passes on something typed into the widget.
	SayCommand Command = C.TL_COMMAND_SAY
	// ModelCommand asks for another model.
	ModelCommand Command = C.TL_COMMAND_MODEL
	// NewsCommand asks what's new in the latest version.
	NewsCommand Command = C.TL_COMMAND_NEWS
	// CheckingCommand turns checking for new versions on or off.
	CheckingCommand Command = C.TL_COMMAND_CHECKING
)

// Status is what the menu bar item says.
type Status struct {
	Symbol string // in the menu bar itself
	State  string
	Task   string
	Paused bool
	Queue  []string
}

// ShowStatus puts TooLazy in the menu bar, with a task queue if canQueue, and
// the choice of another model if canSwitch.
func ShowStatus(canQueue, canSwitch bool) { C.tl_status_init(flag(canQueue), flag(canSwitch)) }

// SetStatus updates the menu bar item.
func SetStatus(status Status) {
	symbol, state, task := C.CString(status.Symbol), C.CString(status.State), C.CString(status.Task)
	defer C.free(unsafe.Pointer(symbol))
	defer C.free(unsafe.Pointer(state))
	defer C.free(unsafe.Pointer(task))
	queue := make([]*C.char, len(status.Queue)+1) // never empty, so there's always a first item to point at
	for index, waiting := range status.Queue {
		queue[index] = C.CString(waiting)
		defer C.free(unsafe.Pointer(queue[index]))
	}
	C.tl_status_set(symbol, state, task, flag(status.Paused), &queue[0], C.int(len(status.Queue)))
}

// ShowVersion offers a newer version in the menu, unless it's "", and shows whether
// TooLazy checks for them.
func ShowVersion(latest string, checking bool) {
	cLatest := C.CString(latest)
	defer C.free(unsafe.Pointer(cLatest))
	C.tl_status_version(cLatest, flag(checking))
}

// NextCommand takes the oldest choice not handled yet. The text is the task to add.
func NextCommand() (Command, string) {
	var text [C.TL_PATH_MAX]C.char
	command := Command(C.tl_status_poll(&text[0], C.int(len(text))))
	return command, C.GoString(&text[0])
}
