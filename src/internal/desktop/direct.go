//go:build darwin

package desktop

import (
	"regexp"
	"strings"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
)

var requestPrefix = regexp.MustCompile(`(?i)^(?:(?:hey[, ]+)?(?:can you |could you |would you |i want you to |please |go ahead and ))+`)
var nextAction = regexp.MustCompile(`(?i),? +(?:and then|then|and) +(open|switch|launch|press|point|click|tap|type|write|scroll|read|new|close|select|go|save|undo)\b`)

// Direct never falls through to a chat provider. Each action sees the
// current desktop again and uses the normal approval and takeover checks.
func (d *Desktop) Direct(text string) (string, bool, error) {
	if report, done, err := d.routine(text); done {
		return report, true, err
	}
	d.trail.over = true
	var reports []string
	for {
		text = requestPrefix.ReplaceAllString(strings.TrimSpace(text), "")
		command, rest := text, ""
		verb, value, _ := strings.Cut(text, " ")
		switch strings.ToLower(verb) {
		case "type", "write":
			// The entire payload is literal, including words such as "then press Return".
			if !strings.HasPrefix(text, phrase.TypeOrder) {
				value = strings.TrimSpace(value)
				if len(value) >= 2 && strings.HasPrefix(value, "\"") && strings.HasSuffix(value, "\"") {
					value = value[1 : len(value)-1]
				}
				if strings.HasPrefix(value, "“") && strings.HasSuffix(value, "”") {
					value = strings.TrimSuffix(strings.TrimPrefix(value, "“"), "”")
				}
				command = phrase.TypeOrder + value + "”"
			}
		default:
			if match := nextAction.FindStringSubmatchIndex(text); match != nil {
				command, rest = text[:match[0]], text[match[2]:]
			}
			command = strings.TrimRight(command, ".?!")
			if name, ok := cutPrefixFold(command, "open up "); ok {
				command = "open " + name
			}
		}
		report, done, err := d.directStep(command)
		if err != nil {
			return "", true, err
		}
		if !done {
			return "", true, notice.Errorf("I couldn't match that command.")
		}
		reports = append(reports, report)
		if rest == "" {
			return strings.Join(reports, ". "), true, nil
		}
		if err := d.session.Check(); err != nil {
			return "", true, err
		}
		if d.session.Spoken() {
			return "", true, notice.Errorf("Stopped the sequence because you spoke.")
		}
		text = rest
	}
}

// Use a live accessibility label first. Where the app paints its own UI,
// only use a unique, exact line of visible text, never an approximate match.
func (d *Desktop) directStep(command string) (string, bool, error) {
	label, point := cutPrefixFold(command, "point at ")
	if point {
		seen, err := d.See(false, 0)
		if err != nil {
			return "", true, err
		}
		if d.last.app.PID == 0 {
			return "", true, notice.Errorf("%s", seen.Text)
		}
		if id, ok := d.named(label); ok {
			return d.quickAction(MoveStep{Target: Target{HasID: true, ID: id}})
		}
	} else {
		report, done, err := d.quick(command)
		if done || err != nil {
			return report, done, err
		}
		if app, ok := cutPrefixFold(command, "close "); ok {
			if name, ok := cutPrefixFold(app, "the "); ok {
				app = name
			}
			return d.closeWindow(app)
		}
		verb, rest, _ := strings.Cut(command, " ")
		if len(phrase.Words(command)) > 12 {
			return "", false, nil
		}
		if !strings.EqualFold(verb, "click") && !strings.EqualFold(verb, "tap") {
			return "", false, nil
		}
		label = strings.TrimSpace(rest)
	}
	if !d.last.opaque || label == "" {
		return "", false, nil
	}
	lines, err := d.windowText()
	if err != nil {
		return "", true, err
	}
	at, ok := uniqueLine(lines, label)
	if !ok {
		return "", false, nil
	}
	if hit := d.host.Under(at, 0); hit.PID != d.last.app.PID {
		return "", true, notice.Errorf("I couldn't verify that label belongs to the front app.")
	}
	p := d.toModel(at)
	target := Target{X: p.X, Y: p.Y}
	if point {
		return d.quickAction(MoveStep{Target: target})
	}
	return d.quickAction(ClickStep{Target: target, Count: 1})
}

func uniqueLine(lines []mac.PixelText, label string) (mac.Point, bool) {
	var at mac.Point
	found := false
	for _, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line.Text), label) {
			if found {
				return mac.Point{}, false
			}
			at, found = mac.Point{X: line.X, Y: line.Y}, true
		}
	}
	return at, found
}

// Close the named app's active window, never force quit or dismiss a save prompt.
func (d *Desktop) closeWindow(name string) (string, bool, error) {
	app, ok := d.host.RunningApp(name)
	if !ok {
		return "", true, notice.Errorf("I couldn't find a running app called %s.", name)
	}
	if front, ok := d.host.FrontApp(); !ok || front.PID != app.PID {
		if _, _, err := d.quickAction(OpenStep{App: name}); err != nil {
			return "", true, err
		}
	}
	if _, err := d.See(false, 0); err != nil {
		return "", true, err
	}
	if d.last.app.PID != app.PID || d.last.focus.Dialog != 0 || d.last.focus.Window == 0 {
		return "", true, notice.Errorf("I couldn't verify the active window of %s.", name)
	}
	return d.quickAction(KeyStep{Keys: "cmd+w"})
}
