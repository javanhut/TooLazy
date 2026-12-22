package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// ordered records what the menu had done.
type ordered struct{ last string }

func (o *ordered) set(change map[string]any)          { o.last = fmt.Sprint("set ", change) }
func (o *ordered) do(action string)                   { o.last = action }
func (o *ordered) control(pid int)                    { o.last = fmt.Sprint("control ", pid) }
func (o *ordered) otherModel()                        { o.last = "other model" }
func (o *ordered) useServer(provider, address string) { o.last = "use " + provider + " " + address }
func (o *ordered) otherServer()                       { o.last = "other server" }
func (o *ordered) enterKey()                          { o.last = "enter key" }
func (o *ordered) removeKey()                         { o.last = "remove key" }
func (o *ordered) addApp()                            { o.last = "add app" }
func (o *ordered) openTooLazy()                       { o.last = "open" }
func (o *ordered) forget()                            { o.last = "forget" }
func (o *ordered) remote(do string)                   { o.last = "remote " + do }
func (o *ordered) pairPhone()                         { o.last = "pair" }
func (o *ordered) stopEverything()                    { o.last = "stop everything" }
func (o *ordered) removePhone(one phone)              { o.last = "remove " + one.ID }
func (o *ordered) quitTooLazy()                       { o.last = "quit all" }
func (o *ordered) quit()                              { o.last = "quit" }

func example() state {
	return state{PID: 7, Mode: modeRun, Opened: true, Activity: "Idle", Where: "gemma runs on this Mac", Sees: true, Displays: []string{"1: big", "2: small"},
		Settings: settings{PermissionMode: "balanced", Provider: "openai", BaseURL: ollama, Model: "gemma", MaxTurns: 50, Images: true, Apps: []string{}, Widget: true}}
}

// find follows titles down the menu. Each is the start of one.
func find(entries []entry, path ...string) (entry, bool) {
	for _, one := range entries {
		if !one.separator && strings.HasPrefix(one.title, path[0]) {
			if len(path) == 1 {
				return one, true
			}
			return find(one.sub, path[1:]...)
		}
	}
	return entry{}, false
}

func TestRemoteAccess(t *testing.T) {
	now, person := example(), &ordered{}
	if _, found := find(menu(view{all: []state{now}, now: now}, person), "Remote Access"); found {
		t.Error("offered by a TooLazy without it")
	}
	phones := []phone{{ID: "1", Name: "Pixel", Connected: true}}
	for _, test := range []struct {
		remote     remote
		path, want string
	}{
		{remote{}, "Remote Access: Off/Turn On", "remote on"},
		{remote{Phones: phones}, "Remote Access: Off/Pixel (connected)/Remove", "remove 1"},
		{remote{On: true, Address: "100.80.0.2:8717"}, "Remote Access: On/Turn Off", "remote off"},
		{remote{On: true, Address: "100.80.0.2:8717"}, "Remote Access: On/Pair a Phone", "pair"},
		{remote{On: true, Problem: "no Tailscale"}, "Remote Access: On/Stop Everything", "stop everything"},
		{remote{On: true, Phones: phones}, "Remote Access: On/Pixel/Remove", "remove 1"},
	} {
		now.Remote = &test.remote
		chosen, found := find(menu(view{all: []state{now}, now: now}, person), strings.Split(test.path, "/")...)
		if !found || chosen.choose == nil {
			t.Errorf("no %s", test.path)
			continue
		}
		if chosen.choose(); person.last != test.want {
			t.Errorf("%s: got %q, want %q", test.path, person.last, test.want)
		}
	}
	now.Remote = &remote{On: true, Problem: "waiting for Tailscale"}
	if _, found := find(menu(view{all: []state{now}, now: now}, person), "Remote Access", "Not reachable: waiting"); !found {
		t.Error("doesn't say why phones can't connect")
	}
	if pair, _ := find(menu(view{all: []state{now}, now: now}, person), "Remote Access", "Pair a Phone"); !pair.disabled {
		t.Error("offers a code without an address to put in it")
	}
	now.Remote = &remote{}
	if _, found := find(menu(view{all: []state{now}, now: now}, person), "Remote Access", "Pair a Phone"); found {
		t.Error("offers a code while remote access is off")
	}
	if _, found := find(menu(view{all: []state{now}, now: now}, person), "Remote Access", "No phones are paired"); !found {
		t.Error("doesn't say that no phones are paired")
	}
	seen := time.Date(2026, 12, 3, 9, 5, 0, 0, time.Local)
	now.Remote = &remote{Phones: []phone{{ID: "1", Name: "Pixel", Seen: seen}}}
	if _, found := find(menu(view{all: []state{now}, now: now}, person), "Remote Access", "Pixel", "Last seen 3 Dec 09:05"); !found {
		t.Error("doesn't say when a phone was last used")
	}
}

func TestChoices(t *testing.T) {
	now := example()
	now.Settings.Apps = []string{"Notes", "Mail"}
	other := state{PID: 8, Mode: modeMCP}
	person := &ordered{}
	entries := menu(view{all: []state{now, other}, now: now, models: []string{"gemma", "qwen"}}, person)
	for _, test := range []struct{ path, want string }{
		{"Model: gemma/qwen", "set map[model:qwen]"},
		{"Model/Other", "other model"},
		{"Server: Ollama/Claude", "use claude https://api.anthropic.com"},
		{"Server/Other", "other server"},
		{"Only Local", "set map[local:true]"},
		{"Thinking: Automatic/High", "set map[effort:high]"},
		{"Turn Limit: 50/100", "set map[max_turns:100]"},
		{"Send Screenshots", "set map[images:false]"},
		{"Positions", "set map[grid:true]"},
		{"Allowed Apps: Notes, Mail/Notes", "set map[apps:[Mail]]"},
		{"Allowed Apps/All Apps", "set map[apps:[]]"},
		{"Permission Mode: Balanced/Strict", "set map[permission_mode:strict]"},
		{"Permission Mode/Balanced", "set map[permission_mode:balanced]"},
		{"Permission Mode/Autonomous", "set map[permission_mode:autonomous]"},
		{"Allowed Apps/Add", "add app"},
		{"Display: Main/2: small", "set map[display:2]"},
		{"Microphone", "set map[microphone:true]"},
		{"Speak", "set map[speak:true]"},
		{"Show the Sloth", "set map[widget:false]"},
		{"Controlling: TooLazy app/For an AI app", "control 8"},
		{"Pause", "pause"},
		{"Stop", "stop"},
		{"Stop and Quit TooLazy", "quit all"},
		{"Quit Menu Bar App", "quit"},
	} {
		one, ok := find(entries, strings.Split(test.path, "/")...)
		if !ok || one.disabled || one.choose == nil {
			t.Errorf("%s can't be chosen: %+v", test.path, one)
			continue
		}
		if one.choose(); person.last != test.want {
			t.Errorf("%s: %s, want %s", test.path, person.last, test.want)
		}
	}
	if !reflect.DeepEqual(now.Settings.Apps, []string{"Notes", "Mail"}) {
		t.Errorf("the menu changed the settings itself: %v", now.Settings.Apps)
	}
}

func TestWhatIsShown(t *testing.T) {
	now := example()
	now.Settings.Model, now.Settings.MaxTurns, now.Settings.BaseURL = "typed", 33, "http://box:1/v1"
	now.Settings.Apps, now.Sees, now.OnGrid, now.Paused, now.Waiting = []string{"Notes"}, false, true, true, true
	entries := menu(view{all: []state{now}, now: now, models: []string{"gemma"}}, &ordered{})
	for path, want := range map[string]entry{
		"TooLazy: Paused (changes apply after this task)": {disabled: true},
		"gemma runs on this Mac":                          {disabled: true},
		"Model: typed/typed":                              {checked: true}, // though the server doesn't list it
		"Server: box:1/Other":                             {checked: true},
		"Turn Limit: 33/33":                               {checked: true},
		"Send Screenshots (this model can't see them)":    {checked: true},
		"Positions from 0 to 1000 (on for this model)":    {checked: true, disabled: true},
		"Allowed Apps: Notes/Notes":                       {checked: true, disabled: true}, // or all apps would be allowed
		"Allowed Apps/All Apps":                           {},
		"Permission Mode: Balanced/Balanced":              {checked: true},
		"Resume":                                          {},
	} {
		one, ok := find(entries, strings.Split(path, "/")...)
		if !ok || one.checked != want.checked || one.disabled != want.disabled {
			t.Errorf("%s: found %v, %+v", path, ok, one)
		}
	}
	if _, ok := find(entries, "Controlling"); ok {
		t.Error("there's nothing to choose between")
	}
}

func TestModesShowWhatTheyHave(t *testing.T) {
	for mode, want := range map[string]map[string]bool{
		modeRun:    {"Model": true, "Microphone": true, "Send": true},
		modeDirect: {"Model": false, "Microphone": true, "Allowed": true},
		modeMCP:    {"Model": false, "Microphone": false, "Speak": false, "Send": true, "Show": true, "Stop": true, "Stop and Quit TooLazy": true},
	} {
		now := example()
		now.Mode = mode
		entries := menu(view{all: []state{now}, now: now}, &ordered{})
		for title, there := range want {
			if _, ok := find(entries, title); ok != there {
				t.Errorf("%s: %s is there: %v", mode, title, ok)
			}
		}
	}
	entries := menu(view{}, &ordered{})
	if one, ok := find(entries, "Forget"); !ok || !one.disabled {
		t.Error("nothing was saved, so there's nothing to forget")
	}
	if _, ok := find(entries, "Open TooLazy"); !ok {
		t.Error("no way to open TooLazy")
	}
}

func TestCamera(t *testing.T) {
	for camera, others := range map[string]string{"on": "off", "off": "on"} {
		now := example()
		now.Camera = camera
		person := &ordered{}
		entries := menu(view{now: now}, person)
		for title, does := range map[string]string{"Camera On": "on", "Camera Off": "off"} {
			one, ok := find(entries, title)
			if !ok || one.disabled || one.checked != (does != others) {
				t.Fatalf("while %s, %s: found %v, %+v", camera, title, ok, one)
			}
			if one.choose(); person.last != "camera_"+does {
				t.Errorf("%s did %q", title, person.last)
			}
		}
	}
	// One without control by hand, or that's too old, doesn't mention a camera.
	if _, ok := find(menu(view{now: example()}, &ordered{}), "Camera"); ok {
		t.Error("offers a camera that can't be switched")
	}
}

func TestClaudeKey(t *testing.T) {
	for source, want := range map[string]map[string]string{
		keyNone:        {"Claude API Key…": "enter key"},
		keySaved:       {"Claude API Key: Saved/Replace": "enter key", "Claude API Key: Saved/Remove": "remove key"},
		keyEnvironment: {"Claude API Key: From the Environment": ""}, // nothing to choose
	} {
		now := example()
		now.Key = source
		person := &ordered{}
		entries := menu(view{all: []state{now}, now: now}, person)
		for path, does := range want {
			one, ok := find(entries, strings.Split(path, "/")...)
			if !ok || one.disabled != (does == "") {
				t.Errorf("%s: %s: found %v, %+v", source, path, ok, one)
				continue
			}
			if does != "" {
				one.choose()
			}
			if person.last != does {
				t.Errorf("%s: %s did %q", source, path, person.last)
			}
		}
	}
	// One that's too old to save a key doesn't say where its key comes from.
	if _, ok := find(menu(view{now: example()}, &ordered{}), "Claude API Key"); ok {
		t.Error("offers to save a key in a TooLazy that can't")
	}
}

func TestPick(t *testing.T) {
	all := []state{{PID: 1}, {PID: 2}}
	for pid, want := range map[int]int{2: 2, 9: 1, 0: 1} {
		if got := pick(all, pid); got.PID != want {
			t.Errorf("%d: got %d", pid, got.PID)
		}
	}
	if got := pick(nil, 1); got.PID != 0 {
		t.Errorf("made one up: %+v", got)
	}
}

func (o *ordered) editToken(address string, remove bool) { o.last = fmt.Sprint(address, " ", remove) }

func TestTokenMenu(t *testing.T) {
	now := example()
	now.OpenAIToken = keySaved
	now.ServerToken = keyNone
	o := &ordered{}
	entries := menu(view{now: now}, o)
	for title, want := range map[string]string{"Replace OpenAI": openAI + " false", "Remove OpenAI": openAI + " true", "Add Ollama": ollama + " false", "Add or Replace Other": " false"} {
		item, ok := find(entries, "API Tokens", title)
		if !ok || item.choose == nil {
			t.Fatalf("missing %s", title)
		}
		item.choose()
		if o.last != want {
			t.Errorf("got %q for %s", o.last, title)
		}
	}
}
