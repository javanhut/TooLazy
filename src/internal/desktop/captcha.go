//go:build darwin

package desktop

import (
	"slices"
	"strings"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
)

// A CAPTCHA is for the person alone. TooLazy never clicks, types into or solves
// one: it shows them where it is, says what's needed, and goes on by itself once
// it's done.

// captchaWords are in what a CAPTCHA says about itself.
var captchaWords = []string{
	"captcha", // reCAPTCHA, hCaptcha and the like
	"not a robot", "are you a robot", "are you human",
	"verify you are human", "verify you're human", "verify you’re human",
	"confirm you are human", "confirm you're human", "confirm you’re human", "human verification",
}

// doneWords say that a CAPTCHA was passed.
var doneWords = []string{"you are verified", "you're verified", "you’re verified", "verification complete", "verification successful"}

func saysAny(text string, words []string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(text, word) })
}

// captcha is one on the screen.
type captcha struct {
	found bool
	// box is what to complete, such as the "I'm not a robot" checkbox.
	box  Element
	area mac.Rect // all of it that's listed, in global points
	// audio is a button for a challenge to listen to instead, if there is one.
	audio *Element
}

// captchaIn finds a CAPTCHA among elements in the order listed.
func captchaIn(elements []Element) captcha {
	var found captcha
	for _, element := range elements {
		if !saysAny(element.Label+" "+element.Value, captchaWords) {
			continue
		}
		if !found.found || element.Role == "AXCheckBox" && found.box.Role != "AXCheckBox" {
			found.box = element
		}
		found.area = union(found.area, element.Frame, found.found)
		found.found = true
	}
	if !found.found {
		return found
	}
	for _, element := range elements {
		if controlRoles[element.Role] && saysAny(element.Label, []string{"audio challenge", "audio"}) {
			found.audio = &element
			found.area = union(found.area, element.Frame, true)
			break
		}
	}
	return found
}

func union(a, b mac.Rect, both bool) mac.Rect {
	if !both {
		return b
	}
	left, top := min(a.X, b.X), min(a.Y, b.Y)
	return mac.Rect{X: left, Y: top, W: max(a.X+a.W, b.X+b.W) - left, H: max(a.Y+a.H, b.Y+b.H) - top}
}

// passed is whether a CAPTCHA is done, going by what's on the screen now: its box
// is ticked, it says so, or it's gone.
func (c captcha) passed(now []Element) bool {
	for _, element := range now {
		if saysAny(element.Label+" "+element.Value, doneWords) {
			return true
		}
		if element.ID == c.box.ID && c.box.Role == "AXCheckBox" && (element.Value == "1" || strings.EqualFold(element.Value, "checked")) {
			return true
		}
	}
	return !captchaIn(now).found
}

// covers is whether a step would touch the CAPTCHA seen last.
func (d *Desktop) coversCaptcha(step Step) bool {
	shown := d.last.captcha
	if !shown.found {
		return false
	}
	on := func(target Target) bool {
		if target.HasID {
			element, ok := d.last.elements[target.ID]
			return ok && (saysAny(element.Label+" "+element.Value, captchaWords) || shown.area.Contains(element.Frame.Mid()))
		}
		space := d.modelSpace()
		return shown.area.Contains(convert(mac.Point{X: target.X, Y: target.Y}, space, d.screen.Bounds))
	}
	switch step := step.(type) {
	case ClickStep:
		return on(step.Target)
	case DragStep:
		return on(step.From) || on(step.To)
	case TypeStep, KeyStep:
		app, err := d.frontApp()
		if err != nil {
			return false
		}
		focused := d.host.Focus(app.PID)
		return focused.Known && (saysAny(focused.Info.Label, captchaWords) || shown.area.Contains(focused.Info.Frame.Mid()))
	}
	return false
}

// handoffTime is how long to wait for the person to complete a CAPTCHA.
var handoffTime = 5 * time.Minute

// handoff has the person complete the CAPTCHA on the screen, and returns once
// they have. Nothing here touches it.
func (d *Desktop) handoff() (string, error) {
	d.handed = true
	app, err := d.frontApp()
	if err != nil {
		return "", err
	}
	found, _ := d.host.Read(app.PID, d.screen.Bounds)
	shown := captchaIn(found)
	if !shown.found {
		return "", notice.Errorf("There's no CAPTCHA on the screen now. Look again before handing anything over.")
	}

	before := d.session.Doing(session.Handing)
	defer d.session.Doing(before)
	d.host.SetActive(false) // it's theirs to use now
	defer d.host.SetActive(true)
	d.marks.put([]pinned{{mark: mac.Mark{Kind: mac.Box, Area: shown.area, Label: "Please complete this CAPTCHA"}}}, time.Now().Add(time.Hour))
	defer d.marks.put(nil, time.Time{})
	d.host.ShowNotes([]mac.Mark{{Kind: mac.Text, Area: mac.Rect{X: shown.area.X + shown.area.W + 24, Y: shown.area.Y}, Label: voiceControlHelp(shown)}})
	defer d.host.ShowNotes(nil)
	if d.Tell != nil {
		d.Tell("There's a CAPTCHA only you can do. Please complete it, and I'll carry on by myself. No mouse? Say “open Voice Control”.")
	}

	deadline := time.Now().Add(handoffTime)
	for {
		pause(400)
		if err := d.session.Check(); err != nil {
			return "", err
		}
		if d.host.UserStopped() {
			return "", notice.Errorf("The user pressed Escape twice to stop. Do not continue unless they ask you to.")
		}
		if d.session.Spoken() {
			return "The user said something before the CAPTCHA was done. Hear them out. If they can't use a mouse or trackpad, " +
				`offer to open Voice Control settings, and do it with {"do":"voice_control"} if they want; then hand over again.`, nil
		}
		now, _ := d.host.Read(app.PID, d.screen.Bounds)
		if shown.passed(now) {
			break
		}
		if time.Now().After(deadline) {
			return "", notice.Errorf("The CAPTCHA wasn't completed within %d minutes. Ask the user whether to go on.", int(handoffTime.Minutes()))
		}
	}
	// Their hand was on the mouse. Let it come to rest; that wasn't taking over.
	for rest := time.Now().Add(3 * time.Second); d.host.UserIdle() < 300*time.Millisecond && time.Now().Before(rest); {
		pause(20)
	}
	d.batchStart = time.Now()
	return "The user completed the CAPTCHA, or it's gone. Carry on with the task from the screen below, without asking them.", nil
}

// voiceControlHelp tells someone who can't use a mouse how to complete a CAPTCHA
// by voice.
func voiceControlHelp(shown captcha) string {
	help := "Please complete this CAPTCHA. TooLazy goes on once it's done.\n\n" +
		"No mouse or trackpad? With Voice Control on, say “show grid”, then the number on the box"
	if label := phrase.Clipped(phrase.OneLine(shown.box.Label), 40); label != "" && shown.box.Role == "AXCheckBox" {
		help += ", or “click " + label + "”"
	}
	help += ". To turn it on, say “open Voice Control” to TooLazy."
	if shown.audio != nil {
		help += "\n\nIt has an audio option: say “click " + phrase.Clipped(phrase.OneLine(shown.audio.Label), 40) + "” to listen instead of picking pictures."
	}
	return help
}

// openVoiceControl shows Voice Control's settings. The person turns it on.
func (d *Desktop) openVoiceControl() (string, error) {
	d.host.OpenVoiceControl()
	return "Opened Voice Control settings. The user turns it on there; then they can say “show grid” and a number to click.", nil
}
