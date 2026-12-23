//go:build darwin

package desktop

import (
	"toolazy/src/internal/notice"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

// CallTool runs a named tool against the desktop, turning any failure into a
// result the model can read and recover from.
func CallTool(desktop *Desktop, name string, arguments map[string]any) tool.Result {
	result, err := dispatchTool(desktop, name, arguments)
	if err != nil {
		return tool.Result{Text: err.Error(), IsError: true}
	}
	return result
}

func dispatchTool(desktop *Desktop, name string, arguments map[string]any) (tool.Result, error) {
	switch name {
	case "see":
		display := 0
		if value := arguments["display"]; value != nil { // some models send null for what they leave out
			if display, _ = wire.Integer(value); display < 1 {
				return tool.Result{}, notice.Errorf("display must be a whole number from 1")
			}
		}
		return desktop.see(toolPicture(arguments), display)
	case "act":
		steps, err := parseSteps(arguments["steps"])
		if err != nil {
			return tool.Result{}, err
		}
		screen := 0
		if value := arguments["screen"]; value != nil {
			if screen, _ = wire.Integer(value); screen < 1 {
				return tool.Result{}, notice.Errorf("screen must be the number of a screen you were shown. Nothing was run.")
			}
		}
		return desktop.act(steps, toolPicture(arguments), screen, true)
	case "show":
		request, err := parseDrawing(arguments)
		if err != nil {
			return tool.Result{}, err
		}
		return desktop.draw(request)
	case "ink":
		return desktop.Ink(arguments)
	default:
		return tool.Result{}, notice.Errorf("Unknown tool %s", name)
	}
}

// An omitted image argument includes a frame without requesting new OS
// permissions. Only an explicit request may prompt for Screen Recording.
func toolPicture(arguments map[string]any) pictureMode {
	enabled, chosen := arguments["image"].(bool)
	if !chosen {
		return pictureDefault
	}
	if enabled {
		return pictureRequested
	}
	return pictureOff
}
