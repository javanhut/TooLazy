//go:build darwin

package mac

// Command is something the person chose in the menu bar.
type Command int

const (
	NoCommand    Command = TL_COMMAND_NONE
	PauseCommand Command = TL_COMMAND_PAUSE
	ResumeChosen Command = TL_COMMAND_RESUME
	StopCommand  Command = TL_COMMAND_STOP
	AddCommand   Command = TL_COMMAND_ADD
	ClearCommand Command = TL_COMMAND_CLEAR
	// MicrophoneCommand turns listening on or off.
	MicrophoneCommand Command = TL_COMMAND_MICROPHONE
	// SayCommand passes on something typed into the widget.
	SayCommand Command = TL_COMMAND_SAY
	// ModelCommand asks for another model.
	ModelCommand Command = TL_COMMAND_MODEL
	// NewsCommand is for the line about a new version.
	NewsCommand Command = TL_COMMAND_NEWS
	// CheckingCommand turns automatic updates on or off.
	CheckingCommand Command = TL_COMMAND_CHECKING
	// These turn control by hand on and off.
	CameraOnCommand  Command = TL_COMMAND_CAMERA_ON
	CameraOffCommand Command = TL_COMMAND_CAMERA_OFF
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
func ShowStatus(canQueue, canSwitch bool) { nativeStatusInit(flag(canQueue), flag(canSwitch)) }

// SetStatus updates the menu bar item.
func SetStatus(status Status) {
	symbol, state, task := terminated(status.Symbol), terminated(status.State), terminated(status.Task)
	queue := make([]*byte, len(status.Queue)+1) // never empty, so there's always a first item to point at
	for index, waiting := range status.Queue {
		queue[index] = terminated(waiting)
	}
	nativeStatusSet(symbol, state, task, flag(status.Paused), &queue[0], int32(len(status.Queue)))
}

// ShowVersion has a line about a new version in the menu, unless it's "", and shows
// whether TooLazy updates by itself. news goes in the menu bar beside the symbol.
func ShowVersion(line, news string, checking bool) {
	cLine, cNews := terminated(line), terminated(news)
	nativeStatusVersion(cLine, cNews, flag(checking))
}

// ShowCamera shows in the menu whether the camera is on, with a way to change that.
func ShowCamera(on bool) { nativeStatusCamera(flag(on)) }

// NextCommand takes the oldest choice not handled yet. The text is the task to add.
func NextCommand() (Command, string) {
	var text [TL_PATH_MAX]byte
	command := Command(nativeStatusPoll(&text[0], int32(len(text))))
	return command, fromHost(&text[0])
}
