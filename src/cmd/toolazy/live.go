//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"toolazy/src/internal/avatar"
	"toolazy/src/internal/control"
	"toolazy/src/internal/desktop"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/provider"
	"toolazy/src/internal/session"
	"toolazy/src/internal/voice"
	"toolazy/src/internal/wire"
)

// live is a running TooLazy's settings, which the person can change at any time.
// What a task depends on is only put to use between tasks, by whoever runs them:
// see take.
type live struct {
	mode    control.Mode
	session *session.Session
	// halt is what stopping does besides ending the task.
	halt     func()
	requests *int
	// quit ends the whole of TooLazy.
	quit func()
	// voice, audio and sloth are nil without a voice, as for another AI app.
	voice *voice.Voice
	audio *voice.Local
	sloth *avatar.Avatar
	// startWidget puts the sloth on the screen the first time.
	startWidget func()
	// installed is whether there's an app of this name.
	installed func(name string) bool
	// suggest has the model picker start with this model next time.
	suggest func(model string)
	// remember keeps the settings for the next time. It may be nil.
	remember func(control.Settings) error
	// key is the saved key for Claude, or nil if there's no use for one.
	key    *claudeKey
	tokens func(string) tokenItem
	// byHand turns the camera on and off, or is nil without control by hand.
	byHand *handSwitch
	// phones is access from the person's phone, or nil without it.
	phones *phones

	// changing is held during a change, which may have to ask a model server.
	changing sync.Mutex
	// tuning is held while the microphone starts over for a change in speaking.
	tuning sync.Mutex

	mu sync.Mutex
	// asked is what the person asked for, and ready what that comes to with the
	// model in use.
	asked command
	ready brain
	fresh bool // ready hasn't been taken yet
	// widget is whether the sloth has been started.
	widget bool
}

// newLive starts from the settings TooLazy was started with.
func newLive(mode control.Mode, asked command, ready brain, session *session.Session) *live {
	return &live{mode: mode, asked: asked, ready: ready, session: session, halt: func() {}, quit: quitSoon, startWidget: func() {},
		installed: installed, suggest: func(string) {}}
}

// quitSoon ends TooLazy as Quit in its own menu does, which lets go of any button or key
// held down. It leaves a moment to answer whoever asked.
func quitSoon() {
	time.AfterFunc(200*time.Millisecond, func() { syscall.Kill(os.Getpid(), syscall.SIGTERM) })
}

// take returns what to work with from now on, and whether that changed since the
// last time.
func (l *live) take() (now brain, changed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	changed, l.fresh = l.fresh, false
	return l.ready, changed
}

// limit puts changed limits to use in an engine.
func limit(engine *desktop.Desktop, before, now desktop.Options) {
	engine.SetPermissionMode(now.PermissionMode)
	if !slices.Equal(before.Apps, now.Apps) {
		engine.Limit(now.Apps)
	}
	if before.Display != now.Display {
		engine.UseDisplay(now.Display)
	}
}

// ShowWidget shows or hides the sloth.
func (l *live) ShowWidget(visible bool) {
	l.mu.Lock()
	start := visible && !l.widget
	l.widget = l.widget || visible
	l.asked.noWidget = !visible
	l.mu.Unlock()
	if start {
		l.startWidget()
	}
	mac.SetWidgetVisible(visible)
}

// wantsWidget is whether the person would have the sloth on the screen.
func (l *live) wantsWidget() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.asked.noWidget
}

func (l *live) settings() control.Settings {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.settingsLocked()
}

func (l *live) settingsLocked() control.Settings {
	asked := l.asked
	settings := settingsOf(asked)
	if l.widget {
		settings.Widget = mac.WidgetVisible() // it has a menu of its own to hide it
	}
	settings.Microphone = l.voice != nil && l.voice.Listening()
	return settings
}

func settingsOf(asked command) control.Settings {
	return control.Settings{
		PermissionMode: asked.options.PermissionMode,
		Provider:       asked.provider, BaseURL: asked.baseURL, Model: asked.model, Local: asked.local, Effort: asked.effort,
		MaxTurns: asked.maxTurns, Images: asked.options.Images, Grid: asked.options.Grid, Display: asked.options.Display,
		Apps: append([]string{}, asked.options.Apps...), Speak: asked.speak, Widget: !asked.noWidget, Microphone: asked.voice,
	}
}

// with is the command with these settings, except for the microphone.
func (c command) with(settings control.Settings) command {
	c.provider, c.baseURL, c.model, c.local = settings.Provider, settings.BaseURL, settings.Model, settings.Local
	c.effort, c.maxTurns, c.speak, c.noWidget = settings.Effort, settings.MaxTurns, settings.Speak, !settings.Widget
	c.options = desktop.Options{PermissionMode: settings.PermissionMode, Apps: settings.Apps, Images: settings.Images, Grid: settings.Grid, Display: settings.Display}
	return c
}

// check says what's wrong with settings that came from outside.
func check(settings control.Settings) error {
	switch {
	case settings.PermissionMode != desktop.Strict && settings.PermissionMode != desktop.Balanced && settings.PermissionMode != desktop.Autonomous:
		return notice.Errorf("Choose Strict, Balanced or Autonomous for the permission mode.")
	case settings.Provider != provider.OpenAI && settings.Provider != provider.Claude:
		return notice.Errorf("The provider must be openai or claude.")
	case !validURL(settings.BaseURL):
		return notice.Errorf("Not a valid URL: %s", settings.BaseURL)
	case settings.MaxTurns <= 0:
		return notice.Errorf("The turn limit must be a positive number.")
	case settings.Display < 0:
		return notice.Errorf("Displays are counted from 1.")
	case slices.ContainsFunc(settings.Apps, func(name string) bool { return strings.TrimSpace(name) == "" }):
		return notice.Errorf("An app needs a name.")
	}
	return nil
}

func validURL(text string) bool {
	address, err := url.Parse(text)
	return err == nil && (address.Scheme == "http" || address.Scheme == "https") && address.Host != ""
}

// suits is whether a change only touches what this mode has.
func suits(mode control.Mode, before, after control.Settings) bool {
	if mode == control.Run {
		return true
	}
	after.PermissionMode = before.PermissionMode
	after.Apps, after.Display, after.Widget = before.Apps, before.Display, before.Widget
	if mode == control.MCP {
		after.Images, after.Grid = before.Images, before.Grid
	} else {
		after.Speak, after.Microphone = before.Speak, before.Microphone
	}
	return reflect.DeepEqual(before, after)
}

// Set changes settings. If the model asked for can't be used, nothing changes.
func (l *live) Set(change json.RawMessage) error {
	l.changing.Lock()
	defer l.changing.Unlock()
	before := l.settings()
	after, err := control.Merge(before, change)
	if err != nil {
		return notice.Errorf("That isn't a setting: %v", err)
	}
	if err := check(after); err != nil {
		return err
	}
	if !suits(l.mode, before, after) {
		return notice.Errorf("This TooLazy doesn't have that setting: %s.",
			map[control.Mode]string{control.MCP: "another AI app is using it", control.Direct: "it runs without a model"}[l.mode])
	}
	if count := len(mac.Displays()); after.Display != before.Display && after.Display > count {
		return notice.Errorf("There is no display %d. This Mac has %d.", after.Display, count)
	}
	for _, name := range after.Apps {
		if !slices.Contains(before.Apps, name) && !l.installed(name) {
			return notice.Errorf(`No app named "%s" was found.`, name)
		}
	}

	l.mu.Lock()
	asked, ready := l.asked.with(after), l.ready
	l.mu.Unlock()
	if ready, err = l.settled(asked, ready, before, after); err != nil {
		return err
	}
	l.mu.Lock()
	l.asked, l.ready, l.fresh = asked, ready, true
	l.mu.Unlock()

	if after.Model != before.Model {
		l.suggest(after.Model)
		if l.sloth != nil {
			when := "Switched models."
			if _, working, _ := l.session.Now(); working {
				when = "Switching after this task."
			}
			l.sloth.Caption(when + " " + ready.where + ".")
		}
	}
	if after.Widget != before.Widget {
		l.ShowWidget(after.Widget)
	}
	if after.Speak != before.Speak {
		go l.tune()
	}
	if after.Microphone != before.Microphone {
		go l.sloth.SetMicrophone(after.Microphone) // it may have to wait for the person's permission
	}
	if l.remember != nil {
		if err := l.remember(after); err != nil {
			return notice.Errorf("It's changed, but won't be remembered: %v", err)
		}
	}
	return nil
}

// changeOf is a change made here instead of outside.
func changeOf(settings map[string]any) json.RawMessage {
	data, _ := wire.Encode(settings) // plain values always encode
	return data
}

func installed(name string) bool {
	if _, running := mac.RunningApp(name); running {
		return true
	}
	_, found := mac.FindApp(name)
	return found
}

// settled is what the settings asked for come to. The conversation goes on unless
// it's with another model.
func (l *live) settled(asked command, ready brain, before, after control.Settings) (brain, error) {
	if l.mode != control.Run {
		return brain{asked, ready.chat}, nil
	}
	moved := after.Provider != before.Provider || after.BaseURL != before.BaseURL || after.Model != before.Model
	refitted := after.Local != before.Local || after.Images != before.Images || after.Grid != before.Grid || after.Effort != before.Effort
	settled := ready.command
	if moved || refitted {
		var err error
		settled, err = fit(context.Background(), asked, asked.model)
		if errors.Is(err, errNotLocal) {
			return brain{}, notice.Errorf("%s doesn't provably run on this Mac, so it can't be used while only local models are allowed.", asked.model)
		}
		if err != nil {
			return brain{}, err
		}
	}
	settled.options.PermissionMode = asked.options.PermissionMode
	settled.maxTurns, settled.options.Apps, settled.options.Display = asked.maxTurns, asked.options.Apps, asked.options.Display
	chat := ready.chat
	if moved {
		var err error
		if chat, err = provider.New(settled.provider, settled.baseURL, settled.model, settled.effort, l.requests); err != nil {
			return brain{}, err
		}
	}
	return brain{settled, chat}, nil
}

// tune has the voice speak or not, as last asked for.
func (l *live) tune() {
	l.tuning.Lock()
	defer l.tuning.Unlock()
	l.mu.Lock()
	speak := l.asked.speak
	l.mu.Unlock()
	l.audio.SetListenOnly(!speak)
	if err := l.voice.SetAloud(speak); err != nil {
		notice.Logf("Couldn't go on listening: %v.", err)
		l.sloth.Caption("I can't listen: " + err.Error())
	}
}

// State is for the menu bar app.
func (l *live) State() control.State {
	doing, working, paused := l.session.Now()
	var key control.KeySource
	if l.key != nil {
		key = l.key.source()
	}
	var camera control.Switch
	if l.byHand != nil {
		camera = control.Off
		if l.byHand.isOn() {
			camera = control.On
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	state := control.State{
		PID: os.Getpid(), Mode: l.mode, Opened: l.asked.opened, Activity: string(doing), Paused: paused,
		Waiting: l.fresh && (working || doing == session.Acting || doing == session.Asking), Where: l.ready.where,
		Settings: l.settingsLocked(), Sees: l.ready.options.Images, OnGrid: l.ready.options.Grid,
		Key: key, Camera: camera,
	}
	state.Remote = l.phones.state()
	state.OpenAIToken = l.tokenSource(provider.OpenAIURL)
	if state.Settings.Provider == provider.OpenAI {
		state.ServerToken = l.tokenSource(state.Settings.BaseURL)
	}
	for index, display := range mac.Displays() {
		state.Displays = append(state.Displays, describeDisplay(index+1, display))
	}
	return state
}

// Do carries out one of the person's orders.
func (l *live) Do(action string) error {
	switch action {
	case "pause":
		l.session.Pause()
	case "resume":
		l.session.Resume()
	case "stop":
		l.session.Stop()
		l.halt()
	case "quit":
		if l.byHand != nil {
			l.byHand.off()
		}
		l.session.Stop()
		l.halt()
		l.quit()
	case "camera_on", "camera_off":
		if l.byHand == nil {
			return notice.Errorf("This TooLazy doesn't have control by hand.")
		}
		l.byHand.turn(action == "camera_on")
	default:
		return notice.Errorf("Unknown action %s", action)
	}
	return nil
}

// Remote turns access from the person's phone on or off, or pairs or removes one.
func (l *live) Remote(change control.RemoteChange) (string, error) {
	if l.phones == nil {
		return "", notice.Errorf("This TooLazy doesn't have remote access. Open the TooLazy app for that, with a model.")
	}
	return l.phones.change(change)
}

// Models lists what a server has, and nothing if it doesn't say.
func (l *live) Models(ctx context.Context, server control.Server) ([]string, error) {
	if l.mode != control.Run || !validURL(server.BaseURL) {
		return nil, notice.Errorf("There's no model server to ask.")
	}
	return provider.Models(ctx, server.Provider, server.BaseURL, server.Local)
}

// SaveKey keeps a key for Claude, or removes it if it's "". If Claude is in use, it
// goes on with the new key, in a fresh conversation.
func (l *live) SaveKey(ctx context.Context, key string) error {
	l.changing.Lock()
	defer l.changing.Unlock()
	if l.key == nil {
		return notice.Errorf("This TooLazy doesn't use a key for Claude.")
	}
	if l.key.source() == control.EnvironmentKey {
		return notice.Errorf("This TooLazy was started with a key in its environment, and uses that one.")
	}
	l.mu.Lock()
	ready := l.ready
	l.mu.Unlock()
	using := ready.provider == provider.Claude && provider.IsAnthropic(ready.baseURL)
	if key = strings.TrimSpace(key); key == "" {
		if using {
			return notice.Errorf("Claude is in use. Switch to another server first, and then remove its key.")
		}
		return l.key.save("")
	}
	if err := l.key.check(ctx, key); err != nil {
		return err
	}
	if err := l.key.save(key); err != nil {
		return notice.Errorf("Couldn't save the key in your keychain: %v", err)
	}
	if !using {
		return nil
	}
	chat, err := provider.New(ready.provider, ready.baseURL, ready.model, ready.effort, l.requests)
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.ready.chat, l.fresh = chat, true
	l.mu.Unlock()
	return nil
}

// listen lets the menu bar app in. TooLazy works just as well without it.
func (l *live) listen() (close func()) {
	folder, err := supportFolder()
	if err == nil {
		close, err = control.Listen(folder, l)
	}
	if err != nil {
		notice.Logf("The menu bar app can't connect: %v.", err)
		return func() {}
	}
	return close
}

// MARK: Remembered settings

func supportFolder() (string, error) {
	folder, err := os.UserConfigDir()
	return filepath.Join(folder, "TooLazy"), err
}

const settingsFile = "settings.json"

// remember keeps settings for the next time the app is opened.
func remember(folder string, settings control.Settings) error {
	return keepSettings(folder, settingsFile, settings)
}

func keepSettings(folder, file string, settings control.Settings) error {
	data, err := wire.Encode(settings)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// Written beside it first, so it's never half a file.
	path := filepath.Join(folder, file)
	if err := os.WriteFile(path+".new", append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// remembered is the command with the settings kept from the last time. It leaves out
// two: the app always starts listening, and it asks which model to use, suggesting
// the last one.
func remembered(folder string, asked command) (command, error) {
	settings, err := readSettings(filepath.Join(folder, settingsFile), asked)
	if errors.Is(err, fs.ErrNotExist) {
		return asked, nil
	}
	if err != nil {
		return asked, err
	}
	settings.Model = asked.model
	return asked.with(settings), nil
}

// readSettings are those of a command, with the ones in a file applied to them.
func readSettings(path string, asked command) (control.Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return control.Settings{}, err
	}
	settings, err := control.Merge(settingsOf(asked), data)
	if err == nil {
		err = check(settings)
	}
	if err != nil {
		return control.Settings{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return settings, nil
}
