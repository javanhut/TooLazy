package desktop

import (
	"strings"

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
		image, chosen := arguments["image"].(bool)
		if !chosen {
			image = desktop.host.CanSee() // or the person would be asked for one that may not be needed
		}
		display := 0
		if value := arguments["display"]; value != nil { // some models send null for what they leave out
			if display, _ = wire.Integer(value); display < 1 {
				return tool.Result{}, notice.Errorf("display must be a whole number from 1")
			}
		}
		result, err := desktop.See(image, display)
		if !chosen && !image && desktop.options.Images && !strings.Contains(result.Text, noPicture) {
			result.Text += "\n" + noPicture
		}
		return result, err
	case "act":
		image, _ := arguments["image"].(bool)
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
		return desktop.Act(steps, image, screen)
	case "show":
		shapes, ok := arguments["shapes"].([]any)
		if !ok {
			return tool.Result{}, notice.Errorf("shapes must be an array of objects")
		}
		seconds := 10.0
		if value, ok := wire.Number(arguments["seconds"]); ok {
			seconds = value
		}
		add, _ := arguments["append"].(bool)
		return desktop.draw(shapes, seconds, add)
	default:
		return tool.Result{}, notice.Errorf("Unknown tool %s", name)
	}
}
