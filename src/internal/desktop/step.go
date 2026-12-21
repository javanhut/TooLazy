//go:build darwin

package desktop

import (
	"toolazy/src/internal/notice"
	"toolazy/src/internal/wire"
)

// Target is where a step points: an element from the latest list, or a point in
// the model's own coordinate space.
type Target struct {
	HasID bool
	ID    int
	X, Y  float64
}

// Step is one action in a batch, parsed and validated up front so a malformed
// batch does nothing at all.
type Step interface{ step() }

type (
	ClickStep struct {
		Target Target
		Right  bool
		Count  int
	}
	MoveStep   struct{ Target Target }
	DragStep   struct{ From, To Target }
	TypeStep   struct{ Text string }
	KeyStep    struct{ Keys string }
	ScrollStep struct {
		Target *Target
		DX, DY float64
	}
	OpenStep struct{ App string }
	WaitStep struct {
		Seconds float64
		Text    *string
	}
	// HandoffStep has the person complete a CAPTCHA, and waits until they have.
	HandoffStep struct{}
	// VoiceControlStep shows Voice Control's settings, for someone who can't use a
	// mouse or trackpad.
	VoiceControlStep struct{}
)

func (ClickStep) step() {}

func (MoveStep) step() {}

func (DragStep) step() {}

func (TypeStep) step() {}

func (KeyStep) step() {}

func (ScrollStep) step() {}

func (OpenStep) step() {}

func (WaitStep) step() {}

func (HandoffStep) step() {}

func (VoiceControlStep) step() {}

// parsePair reads a position written as [x,y].
func parsePair(value any) (x, y float64, ok bool) {
	pair, _ := value.([]any)
	if len(pair) != 2 {
		return 0, 0, false
	}
	x, hasX := wire.Number(pair[0])
	y, hasY := wire.Number(pair[1])
	return x, y, hasX && hasY
}

// parseTarget reads an element number, or a position. That can also come as two
// separate numbers, which is how models were once told to give it.
func parseTarget(object map[string]any, idKey, atKey, xKey, yKey string) (Target, error) {
	if id, ok := wire.Integer(object[idKey]); ok {
		return Target{HasID: true, ID: id}, nil
	}
	if x, y, ok := parsePair(object[atKey]); ok {
		return Target{X: x, Y: y}, nil
	}
	x, hasX := wire.Number(object[xKey])
	y, hasY := wire.Number(object[yKey])
	if hasX && hasY {
		return Target{X: x, Y: y}, nil
	}
	return Target{}, notice.Errorf("needs either %s, or %s as [x,y]", idKey, atKey)
}

// parseStep turns one JSON object into a step, or says why it can't.
func parseStep(object map[string]any) (Step, error) {
	text := func(key string) (string, error) {
		value, ok := object[key].(string)
		if !ok || value == "" {
			return "", notice.Errorf("needs %s", key)
		}
		return value, nil
	}

	action, _ := object["do"].(string)
	switch action {
	case "click", "double_click", "right_click", "move":
		at, err := parseTarget(object, "id", "at", "x", "y")
		if err != nil {
			return nil, err
		}
		switch action {
		case "double_click":
			return ClickStep{Target: at, Count: 2}, nil
		case "right_click":
			return ClickStep{Target: at, Right: true, Count: 1}, nil
		case "move":
			return MoveStep{Target: at}, nil
		default:
			return ClickStep{Target: at, Count: 1}, nil
		}
	case "drag":
		from, err := parseTarget(object, "id", "at", "x", "y")
		if err != nil {
			return nil, err
		}
		to, err := parseTarget(object, "to_id", "to", "to_x", "to_y")
		if err != nil {
			return nil, err
		}
		return DragStep{From: from, To: to}, nil
	case "type":
		value, err := text("text")
		if err != nil {
			return nil, err
		}
		return TypeStep{Text: value}, nil
	case "key":
		value, err := text("keys")
		if err != nil {
			return nil, err
		}
		return KeyStep{Keys: value}, nil
	case "scroll":
		dx, _ := wire.Number(object["dx"])
		dy, _ := wire.Number(object["dy"])
		if dx == 0 && dy == 0 {
			return nil, notice.Errorf("needs dy or dx")
		}
		step := ScrollStep{DX: dx, DY: dy}
		if at, err := parseTarget(object, "id", "at", "x", "y"); err == nil {
			step.Target = &at
		}
		return step, nil
	case "open":
		value, err := text("app")
		if err != nil {
			return nil, err
		}
		return OpenStep{App: value}, nil
	case "wait":
		var wanted *string
		if value, ok := object["text"].(string); ok && value != "" {
			wanted = &value
		}
		// The most to wait: it ends as soon as the text shows, or the screen settles.
		seconds, ok := wire.Number(object["seconds"])
		if !ok {
			seconds = 5
			if wanted == nil {
				seconds = 3
			}
		}
		return WaitStep{Seconds: min(max(seconds, 0), 30), Text: wanted}, nil
	case "handoff":
		return HandoffStep{}, nil
	case "voice_control":
		return VoiceControlStep{}, nil
	case "":
		return nil, notice.Errorf("unknown action (missing \"do\")")
	default:
		return nil, notice.Errorf("unknown action %s", action)
	}
}

// parseSteps validates a whole batch before anything runs.
func parseSteps(value any) ([]Step, error) {
	// Some models double-encode nested arrays as a JSON string.
	if text, ok := value.(string); ok {
		value, _ = wire.Decode([]byte(text)) // nil on failure, which is rejected below
	}
	list, ok := value.([]any)
	if !ok || len(list) == 0 {
		return nil, notice.Errorf(`steps must be a non-empty array of objects, e.g. [{"do":"click","id":3}]`)
	}
	steps := make([]Step, 0, len(list))
	for index, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, notice.Errorf("Step %d is not an object. Nothing was run.", index+1)
		}
		step, err := parseStep(object)
		if err != nil {
			return nil, notice.Errorf("Step %d %s. Nothing was run.", index+1, err)
		}
		steps = append(steps, step)
	}
	return steps, nil
}
