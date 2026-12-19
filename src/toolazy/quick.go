package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Quick navigation: plain commands such as "scroll down" or "open Safari" that
// need no model, so they run at once and nothing leaves the Mac. They are the same
// steps a model would ask for, and go through the same checks and approvals.

// shortcuts are commands that are one key press in nearly every app.
var shortcuts = map[string]string{
	"go back": "cmd+[", "go forward": "cmd+]",
	"new tab": "cmd+t", "close tab": "cmd+w", "close the tab": "cmd+w", "close this tab": "cmd+w", "reopen tab": "cmd+shift+t",
	"next tab": "ctrl+tab", "previous tab": "ctrl+shift+tab",
	"new window": "cmd+n", "next window": "cmd+`", "reload": "cmd+r", "refresh": "cmd+r",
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

// typeOrder starts an order to type exactly what follows, up to a closing quote.
// Without quotes, "type a letter to Sam" is for the model.
const typeOrder = "type “"

// spokenKeys are keys the way people say them.
var spokenKeys = strings.NewReplacer(
	"command", "cmd", "control", "ctrl", "option", "alt", "enter", "return", "plus", "+", "minus", "-",
	"space bar", "space", "page up", "pageup", "page down", "pagedown")

// quickStep is the step a plain command asks for. Anything that isn't clearly one
// is left to the model.
func (d *Desktop) quickStep(text string) (Step, bool) {
	if typed, ok := strings.CutPrefix(text, typeOrder); ok {
		typed, closed := strings.CutSuffix(typed, "”")
		return TypeStep{Text: typed}, closed && typed != ""
	}
	words := spokenWords(text)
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
		keys := strings.ReplaceAll(oneLine(spokenKeys.Replace(strings.ToLower(name))), " ", "+")
		if _, err := parseChord(keys); err == nil {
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
	wanted := strings.Join(spokenWords(name), " ")
	for _, element := range d.last.elements {
		if controlRoles[element.Role] && wanted != "" && strings.Join(spokenWords(element.Label), " ") == wanted {
			if ok {
				return 0, false
			}
			id, ok = element.ID, true
		}
	}
	return id, ok
}

// Quick carries out a plain command without a model. done is false if it isn't
// one, and nothing has happened.
func (d *Desktop) Quick(text string) (report string, done bool, err error) {
	switch strings.Join(spokenWords(text), " ") {
	case "clear the screen", "clear the drawings", "clear drawings", "clear the notes":
		result, err := d.Show(nil, 0)
		return result.Text, true, err
	}
	if len(spokenWords(text)) > 12 && !strings.HasPrefix(text, typeOrder) {
		return "", false, nil
	}
	// Opening an app needs no look at the screen. The rest is about what's there now.
	step, ok := d.quickStep(text)
	if _, opens := step.(OpenStep); !ok || !opens {
		verb, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(text)), " ")
		if !ok && verb != "click" && verb != "tap" && verb != "press" && verb != "hit" {
			return "", false, nil
		}
		if _, err := d.See(false, 0); err != nil {
			return "", true, err
		}
		if step, ok = d.quickStep(text); !ok {
			return "", false, nil
		}
	}
	result, err := d.Act([]Step{step}, false, 0)
	if err != nil {
		return "", true, err
	}
	report, _, _ = strings.Cut(result.Text, "\n\n")
	report = strings.TrimPrefix(strings.TrimPrefix(report, "1. "), "FAILED: ")
	report = elementNumber.ReplaceAllString(report, "") // those are for models
	if result.IsError {
		return "", true, fail("%s", report)
	}
	return report, true, nil
}
