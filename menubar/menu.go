package main

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// entry is one line of the menu.
type entry struct {
	title     string
	checked   bool
	disabled  bool
	separator bool
	choose    func()
	sub       []entry
}

var separator = entry{separator: true}

// orders is what the menu can have done.
type orders interface {
	set(change map[string]any)
	do(action string)
	control(pid int)
	otherModel()
	useServer(provider, address string)
	otherServer()
	enterKey()
	editToken(address string, remove bool)
	removeKey()
	addApp()
	openTooLazy()
	forget()
	remote(do string)
	pairPhone()
	removePhone(one phone)
	stopEverything()
	quitTooLazy()
	quit()
}

// view is what the menu shows.
type view struct {
	all    []state // every TooLazy that's running
	now    state   // the one being controlled
	models []string
	// kept is whether there are settings from an earlier run.
	kept bool
}

const (
	ollama = "http://localhost:11434/v1"
	llama  = "http://localhost:8080/v1"
	claude = "https://api.anthropic.com"
)

var servers = []struct{ name, provider, address string }{
	{"Ollama", "openai", ollama},
	{"llama.cpp", "openai", llama},
	{"Claude", "claude", claude},
	{"OpenAI", "openai", openAI},
}

func serverName(provider, address string) string {
	for _, known := range servers {
		if known.provider == provider && known.address == address {
			return known.name
		}
	}
	if parsed, err := url.Parse(address); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return address
}

// menu lays out the whole menu.
func menu(shown view, person orders) []entry {
	now := shown.now
	leave := entry{title: "Quit Menu Bar App", choose: person.quit}
	if now.PID == 0 {
		return []entry{
			{title: "TooLazy isn't running", disabled: true},
			{title: "Open TooLazy", choose: person.openTooLazy},
			{title: "Forget Saved Settings…", disabled: !shown.kept, choose: person.forget},
			separator, leave,
		}
	}
	entries := []entry{{title: heading(now), disabled: true}}
	if about := about(now); about != "" {
		entries = append(entries, entry{title: about, disabled: true})
	}
	if len(shown.all) > 1 {
		choice := entry{title: "Controlling: " + kind(now)}
		for _, one := range shown.all {
			choice.sub = append(choice.sub, entry{title: fmt.Sprintf("%s (process %d)", kind(one), one.PID), checked: one.PID == now.PID,
				choose: func() { person.control(one.PID) }})
		}
		entries = append(entries, choice)
	}
	entries = append(entries, separator)
	if now.Mode == modeRun {
		entries = append(entries, thinking(shown, person)...)
		entries = append(entries, separator)
	}
	entries = append(entries, seeing(now, person)...)
	entries = append(entries, separator)
	toggle := func(title, name string, on bool) entry {
		return entry{title: title, checked: on, choose: func() { person.set(map[string]any{name: !on}) }}
	}
	if now.Mode != modeMCP {
		entries = append(entries,
			toggle("Microphone", "microphone", now.Settings.Microphone),
			toggle("Speak Replies Aloud", "speak", now.Settings.Speak))
	}
	if now.Camera != "" {
		entries = append(entries,
			entry{title: "Camera On", checked: now.Camera == "on", choose: func() { person.do("camera_on") }},
			entry{title: "Camera Off", checked: now.Camera == "off", choose: func() { person.do("camera_off") }})
	}
	entries = append(entries, toggle("Show the Sloth", "widget", now.Settings.Widget))
	if now.Remote != nil {
		entries = append(entries, remoteMenu(*now.Remote, person))
	}
	entries = append(entries, separator)
	if now.Paused {
		entries = append(entries, entry{title: "Resume", choose: func() { person.do("resume") }})
	} else {
		entries = append(entries, entry{title: "Pause", choose: func() { person.do("pause") }})
	}
	return append(entries, entry{title: "Stop", choose: func() { person.do("stop") }}, separator,
		entry{title: "Stop and Quit TooLazy", choose: person.quitTooLazy}, leave)
}

// remoteMenu is about access from the person's phone. Turning it off is the first thing
// in it, and takes one click.
func remoteMenu(now remote, person orders) entry {
	if !now.On {
		item := entry{title: "Remote Access: Off", sub: []entry{{title: "Turn On…", choose: func() { person.remote("on") }}}}
		if now.Problem != "" {
			item.sub = append(item.sub, entry{title: now.Problem, disabled: true})
		}
		return withPhones(item, now, person)
	}
	item := entry{title: "Remote Access: On", checked: true, sub: []entry{{title: "Turn Off and Stop Phone Tasks", choose: func() { person.remote("off") }}}}
	where := "Listening at " + now.Address
	if now.Address == "" {
		where = "Not reachable: " + now.Problem
	}
	item.sub = append(item.sub, entry{title: where, disabled: true},
		// Without an address there's nothing to put in a code.
		entry{title: "Pair a Phone…", disabled: now.Address == "", choose: person.pairPhone})
	item = withPhones(item, now, person)
	item.sub = append(item.sub, separator, entry{title: "Stop Everything and Turn Off", choose: person.stopEverything})
	return item
}

func withPhones(item entry, now remote, person orders) entry {
	item.sub = append(item.sub, separator)
	if len(now.Phones) == 0 {
		item.sub = append(item.sub, entry{title: "No phones are paired", disabled: true})
	}
	for _, one := range now.Phones {
		title, seen := one.Name, "Last seen "+one.Seen.Local().Format("2 Jan 15:04")
		if one.Connected {
			title, seen = title+" (connected)", "Connected now"
		}
		item.sub = append(item.sub, entry{title: title, sub: []entry{{title: seen, disabled: true}, {title: "Remove…", choose: func() { person.removePhone(one) }}}})
	}
	return item
}

func heading(now state) string {
	doing := now.Activity
	if now.Paused {
		doing = "Paused"
	}
	if now.Waiting {
		doing += " (changes apply after this task)"
	}
	return "TooLazy: " + doing
}

// about says where the model runs.
func about(now state) string {
	switch now.Mode {
	case modeMCP:
		return "An AI app is using it, and chooses the model"
	case modeDirect:
		return "Runs plain commands, without a model"
	}
	return now.Where
}

func kind(one state) string {
	switch {
	case one.Opened:
		return "TooLazy app"
	case one.Mode == modeMCP:
		return "For an AI app"
	}
	return "In a terminal"
}

// options is a submenu to pick one value for a setting from.
func options[T comparable](person orders, title, name string, now T, choices []T, call func(T) string) entry {
	if !slices.Contains(choices, now) {
		choices = append(slices.Clone(choices), now) // given on the command line
	}
	choice := entry{title: title + ": " + call(now)}
	for _, value := range choices {
		choice.sub = append(choice.sub, entry{title: call(value), checked: value == now, choose: func() { person.set(map[string]any{name: value}) }})
	}
	return choice
}

// thinking is about the model.
func thinking(shown view, person orders) []entry {
	now := shown.now.Settings
	models := shown.models
	if !slices.Contains(models, now.Model) {
		models = append([]string{now.Model}, models...)
	}
	model := options(person, "Model", "model", now.Model, models, func(name string) string { return name })
	model.sub = append(model.sub, entry{title: "Other Model…", choose: person.otherModel})

	place := entry{title: "Server: " + serverName(now.Provider, now.BaseURL)}
	known := false
	for _, one := range servers {
		using := one.provider == now.Provider && one.address == now.BaseURL
		known = known || using
		place.sub = append(place.sub, entry{title: one.name, checked: using, choose: func() { person.useServer(one.provider, one.address) }})
	}
	place.sub = append(place.sub, entry{title: "Other Server…", checked: !known, choose: person.otherServer})

	entries := []entry{model, place}
	if shown.now.OpenAIToken != "" {
		entries = append(entries, tokenMenu(shown.now, person))
	}
	switch shown.now.Key {
	case keyNone:
		entries = append(entries, entry{title: "Claude API Key…", choose: person.enterKey})
	case keySaved:
		entries = append(entries, entry{title: "Claude API Key: Saved", sub: []entry{
			{title: "Replace…", choose: person.enterKey},
			{title: "Remove…", choose: person.removeKey},
		}})
	case keyEnvironment:
		entries = append(entries, entry{title: "Claude API Key: From the Environment", disabled: true})
	}
	return append(entries, []entry{
		{title: "Only Local Models", checked: now.Local, choose: func() { person.set(map[string]any{"local": !now.Local}) }},
		options(person, "Thinking", "effort", now.Effort, []string{"", "none", "low", "medium", "high"}, func(effort string) string {
			if effort == "" {
				return "Automatic"
			}
			return strings.ToUpper(effort[:1]) + effort[1:]
		}),
		options(person, "Turn Limit", "max_turns", now.MaxTurns, []int{10, 25, 50, 100, 200}, func(turns int) string { return fmt.Sprint(turns) }),
	}...)
}

// seeing is about what the AI gets to see and use.
func seeing(now state, person orders) []entry {
	using := now.Settings
	pictures := entry{title: "Send Screenshots", checked: using.Images, choose: func() { person.set(map[string]any{"images": !using.Images}) }}
	if using.Images && !now.Sees {
		pictures.title += " (this model can't see them)"
	}
	grid := entry{title: "Positions from 0 to 1000", checked: now.OnGrid, choose: func() { person.set(map[string]any{"grid": !using.Grid}) }}
	if now.OnGrid && !using.Grid {
		grid.title, grid.disabled = grid.title+" (on for this model)", true
	}

	apps := entry{title: "Allowed Apps: All", sub: []entry{
		{title: "All Apps", checked: len(using.Apps) == 0, choose: func() { person.set(map[string]any{"apps": []string{}}) }},
		{title: "Add an App…", choose: person.addApp},
	}}
	if len(using.Apps) > 0 {
		apps.title = "Allowed Apps: " + strings.Join(using.Apps, ", ")
	}
	for index, name := range using.Apps {
		// An empty list allows everything. That takes choosing All Apps, not taking
		// away the last one.
		apps.sub = append(apps.sub, entry{title: name, checked: true, disabled: len(using.Apps) == 1, choose: func() {
			person.set(map[string]any{"apps": slices.Delete(slices.Clone(using.Apps), index, index+1)})
		}})
	}

	displays := []int{0}
	for index := range now.Displays {
		displays = append(displays, index+1)
	}
	display := options(person, "Display", "display", using.Display, displays, func(number int) string {
		switch {
		case number == 0:
			return "Main"
		case number <= len(now.Displays):
			return now.Displays[number-1]
		}
		return fmt.Sprint(number)
	})
	entries := []entry{pictures, grid, apps}
	// Older engines don't advertise a permission mode.
	if using.PermissionMode != "" {
		entries = append(entries, options(person, "Permission Mode", "permission_mode", using.PermissionMode,
			[]string{"strict", "balanced", "autonomous"}, func(mode string) string { return strings.ToUpper(mode[:1]) + mode[1:] }))
	}
	return append(entries, display)
}
