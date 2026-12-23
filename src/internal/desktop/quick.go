//go:build darwin

package desktop

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"toolazy/src/internal/keyboard"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
)

// Quick navigation: plain commands such as "scroll down" or "open Safari" that
// need no model, so they run at once and nothing leaves the Mac. They are the same
// steps a model would ask for, and go through the same checks and approvals.

// shortcuts are commands that are one key press in nearly every app.
var shortcuts = map[string]string{
	"go back": "cmd+[", "go forward": "cmd+]",
	"new tab": "cmd+t", "close tab": "cmd+w", "close the tab": "cmd+w", "close this tab": "cmd+w", "reopen tab": "cmd+shift+t",
	"next tab": "ctrl+tab", "previous tab": "ctrl+shift+tab",
	"close window": "cmd+w", "close the window": "cmd+w", "close this window": "cmd+w", "new window": "cmd+n", "next window": "cmd+`", "reload": "cmd+r", "refresh": "cmd+r",
	"undo": "cmd+z", "undo that": "cmd+z", "redo": "cmd+shift+z", "copy": "cmd+c", "copy that": "cmd+c", "paste": "cmd+v",
	"select all": "cmd+a", "save": "cmd+s", "find": "cmd+f",
	"zoom in": "cmd+=", "zoom out": "cmd+-", "full screen": "ctrl+cmd+f",
}

// scrolls are in parts of the screen's height.
var scrolls = map[string]float64{
	"scroll down": 0.6, "scroll up": -0.6, "scroll": 0.6, "keep scrolling": 0.6, "page down": 0.9, "page up": -0.9,
	"scroll down a bit": 0.25, "scroll up a bit": -0.25, "scroll down a little": 0.25, "scroll up a little": -0.25,
	"scroll down a lot": 2, "scroll up a lot": -2,
	"scroll to the top": -12, "scroll to the bottom": 12,
}

// spokenKeys are keys the way people say them.
var spokenKeys = strings.NewReplacer(
	"command", "cmd", "control", "ctrl", "option", "alt", "enter", "return", "plus", "+", "minus", "-",
	"space bar", "space", "page up", "pageup", "page down", "pagedown")

// quickStep is the step a plain command asks for. Anything that isn't clearly one
// is left to the model.
func (d *Desktop) quickStep(text string) (Step, bool) {
	if typed, ok := strings.CutPrefix(text, phrase.TypeOrder); ok {
		typed, closed := strings.CutSuffix(typed, "”")
		return TypeStep{Text: typed}, closed && typed != ""
	}
	words := phrase.Words(text)
	for len(words) > 1 && words[len(words)-1] == "please" {
		words = words[:len(words)-1]
	}
	plain := strings.Join(words, " ")
	if keys, ok := shortcuts[plain]; ok {
		return KeyStep{Keys: keys}, true
	}
	if amount, ok := scrolls[plain]; ok {
		return ScrollStep{DY: amount * d.modelSpace().H}, true
	}
	verb, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	verb = strings.ToLower(verb)
	name := strings.TrimRight(strings.TrimSpace(rest), ".!")
	for _, before := range []string{"to ", "the ", "on "} {
		if cut, ok := cutPrefixFold(name, before); ok {
			name = cut
		}
	}
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return nil, false
	}
	switch verb {
	case "open", "launch", "switch", "go", "start":
		if verb == "switch" || verb == "go" {
			if _, ok := cutPrefixFold(strings.TrimSpace(rest), "to "); !ok {
				return nil, false
			}
		}
		for _, app := range []string{name, strings.TrimSuffix(strings.TrimSuffix(name, " app"), " App")} {
			if _, running := d.host.RunningApp(app); running {
				return OpenStep{App: app}, true
			}
			if _, found := d.host.FindApp(app); found {
				return OpenStep{App: app}, true
			}
		}
	case "press", "hit":
		keys := strings.ReplaceAll(phrase.OneLine(spokenKeys.Replace(strings.ToLower(name))), " ", "+")
		if _, err := keyboard.Parse(keys); err == nil {
			return KeyStep{Keys: keys}, true
		}
		fallthrough
	case "click", "tap":
		name = strings.TrimSuffix(strings.TrimSuffix(name, " button"), " Button")
		if id, ok := d.named(name); ok {
			return ClickStep{Target: Target{HasID: true, ID: id}, Count: 1}, true
		}
	}
	return nil, false
}

var elementNumber = regexp.MustCompile(`\[\d+\] `)

func cutPrefixFold(text, prefix string) (string, bool) {
	if len(text) < len(prefix) || !strings.EqualFold(text[:len(prefix)], prefix) {
		return text, false
	}
	return strings.TrimSpace(text[len(prefix):]), true
}

// named finds the one control on the latest screen with exactly this name. If
// there are several, which one is meant isn't ours to guess.
func (d *Desktop) named(name string) (id int, ok bool) {
	wanted := strings.Join(phrase.Words(name), " ")
	for _, element := range d.last.elements {
		if controlRoles[element.Role] && wanted != "" && strings.Join(phrase.Words(element.Label), " ") == wanted {
			if ok {
				return 0, false
			}
			id, ok = element.ID, true
		}
	}
	return id, ok
}

// Quick carries out a plain command or a routine without a model. done is false if
// it's neither, and nothing has happened, or if the model has to finish a routine:
// then Situation says how far it got.
func (d *Desktop) Quick(text string) (report string, done bool, err error) {
	d.leftover = ""
	report, done, err = d.routine(text)
	var cut cutShort
	if errors.As(err, &cut) {
		notice.Logf("%v", cut)
		d.leftover = cut.forModel()
		return "", false, nil
	}
	if done {
		return report, true, err
	}
	d.trail.over = true
	return d.quick(text)
}

// quick is Quick for a plain command.
func (d *Desktop) quick(text string) (report string, done bool, err error) {
	switch strings.Join(phrase.Words(text), " ") {
	case "read the screen", "read my screen", "read screen", "read this field":
		seen, err := d.See(false, 0)
		if err != nil {
			return "", true, err
		}
		if d.last.app.PID == 0 {
			return "", true, notice.Errorf("%s", seen.Text)
		}
		info := d.last.focus.Info
		if info.Secure {
			return "The focused field is private.", true, nil
		}
		text := phrase.OneLine(info.Value)
		if text == "" && d.last.opaque {
			lines, err := d.windowText()
			if err != nil {
				return "", true, err
			}
			var visible []string
			for _, line := range lines {
				visible = append(visible, line.Text)
			}
			text = phrase.OneLine(strings.Join(visible, " "))
		}
		if text == "" {
			var parts []string
			for n := 1; n <= len(d.last.elements); n++ {
				el := d.last.elements[n]
				if label := phrase.OneLine(phrase.OrElse(el.Label, el.Value)); label != "" && label != "(hidden)" {
					parts = append(parts, label)
				}
				if len(parts) >= 8 {
					break
				}
			}
			text = strings.Join(parts, ", ")
		}
		return d.last.app.Name + ". " + phrase.Clipped(phrase.OrElse(text, "No readable text in this window."), 500), true, nil
	case "clear the screen", "clear the drawings", "clear drawings", "clear the notes":
		result, err := d.Show(nil, 0)
		if err == nil && len(d.ink) > 0 {
			_, err = d.Ink(map[string]any{"clear": true})
		}
		if d.Cleared != nil {
			d.Cleared()
		}
		return result.Text, true, err
	}
	if clickThis[strings.TrimSuffix(strings.Join(phrase.Words(text), " "), " please")] {
		if report, done, err := d.clickPointed(); done {
			return report, true, err
		}
		return "", false, nil
	}
	if len(phrase.Words(text)) > 12 && !strings.HasPrefix(text, phrase.TypeOrder) {
		return "", false, nil
	}
	// Opening an app needs no look at the screen. The rest is about what's there now.
	step, ok := d.quickStep(text)
	if _, opens := step.(OpenStep); !ok || !opens {
		verb, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(text)), " ")
		if !ok && verb != "click" && verb != "tap" && verb != "press" && verb != "hit" {
			return "", false, nil
		}
		seen, err := d.See(false, 0)
		if err != nil {
			return "", true, err
		}
		if d.last.app.PID == 0 {
			return "", true, notice.Errorf("%s", seen.Text)
		}
		if step, ok = d.quickStep(text); !ok {
			return "", false, nil
		}
	}
	return d.quickAction(step)
}

func (d *Desktop) quickAction(step Step) (report string, done bool, err error) {
	result, err := d.act([]Step{step}, pictureAutomatic, 0, false)
	if err != nil {
		return "", true, err
	}
	report, _, _ = strings.Cut(result.Text, "\n\n")
	report = strings.TrimPrefix(strings.TrimPrefix(report, "1. "), "FAILED: ")
	report = elementNumber.ReplaceAllString(report, "") // those are for models
	if result.IsError {
		return "", true, notice.Errorf("%s", report)
	}
	return report, true, nil
}
