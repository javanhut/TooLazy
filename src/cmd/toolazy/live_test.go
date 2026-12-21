//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/control"
	"toolazy/src/internal/desktop"
	"toolazy/src/internal/provider"
	"toolazy/src/internal/session"
	"toolazy/src/internal/voice"
	"toolazy/src/internal/voice/voicetest"
)

// models is a server like Ollama. Its models' names say what they're like.
func models(t *testing.T) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body := string(data)
		switch {
		case strings.Contains(body, "missing"):
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(body, "cloud"):
			io.WriteString(w, `{"remote_host":"https://ollama.com","capabilities":["tools","vision"]}`)
		case strings.Contains(body, "talker"):
			io.WriteString(w, `{"details":{"format":"gguf"},"capabilities":["completion"]}`)
		case strings.Contains(body, "qwen"):
			io.WriteString(w, `{"details":{"format":"gguf","family":"qwen35"},"capabilities":["tools"]}`)
		default:
			io.WriteString(w, `{"details":{"format":"gguf"},"capabilities":["tools","vision"]}`)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/v1"
}

func startLive(t *testing.T, mode control.Mode, model string) *live {
	t.Helper()
	asked, requests := command{name: "run", provider: provider.OpenAI, baseURL: models(t), model: model, maxTurns: 50, noWidget: true, options: desktop.Options{PermissionMode: desktop.Balanced, Images: true}}, 0
	first, err := prepare(context.Background(), asked, model, &requests)
	if err != nil {
		t.Fatal(err)
	}
	settings := newLive(mode, asked, *first, session.New(nil))
	settings.requests = &requests
	settings.installed = func(name string) bool { return name != "Nonsense" }
	return settings
}

func set(settings *live, change string) error { return settings.Set(json.RawMessage(change)) }

func TestChangingTheModel(t *testing.T) {
	settings := startLive(t, control.Run, "gemma")
	suggested := ""
	settings.suggest = func(model string) { suggested = model }
	before, changed := settings.take()
	if changed {
		t.Error("nothing changed yet")
	}
	if err := set(settings, `{"model":"qwen"}`); err != nil {
		t.Fatal(err)
	}
	if state := settings.State(); state.Settings.Model != "qwen" || state.Sees || !state.OnGrid || !state.Settings.Images || state.Settings.Grid {
		t.Errorf("a blind model on a grid: %+v", state)
	}
	now, changed := settings.take()
	if !changed || now.chat == before.chat || now.model != "qwen" || now.options.Images || !now.options.Grid || suggested != "qwen" {
		t.Errorf("got %+v, suggested %q", now, suggested)
	}
	if _, changed := settings.take(); changed {
		t.Error("taken twice")
	}
	// What suited that model doesn't stick to the next.
	if err := set(settings, `{"model":"gemma"}`); err != nil {
		t.Fatal(err)
	}
	if now, _ := settings.take(); !now.options.Images || now.options.Grid {
		t.Errorf("back again: %+v", now.options)
	}
}

// Everything but another model goes on with the same conversation.
func TestSettingsKeepTheConversation(t *testing.T) {
	settings := startLive(t, control.Run, "gemma")
	before, _ := settings.take()
	for _, change := range []string{`{"effort":"high"}`, `{"max_turns":7}`, `{"images":false}`, `{"apps":["Notes"]}`, `{"grid":true}`, `{"local":true}`} {
		if err := set(settings, change); err != nil {
			t.Errorf("%s: %v", change, err)
		}
	}
	now, changed := settings.take()
	want := desktop.Options{PermissionMode: desktop.Balanced, Apps: []string{"Notes"}, Grid: true}
	if !changed || now.chat != before.chat || now.effort != "high" || now.maxTurns != 7 || !now.local || !reflect.DeepEqual(now.options, want) {
		t.Errorf("got %+v", now)
	}
}

func TestRefusedChangesChangeNothing(t *testing.T) {
	settings := startLive(t, control.Run, "big-cloud")
	before := settings.settings()
	for change, why := range map[string]string{
		`{"local":true}`:                       "doesn't provably run on this Mac",
		`{"model":"talker"}`:                   "can't call tools",
		`{"model":"gemma","shoe":1}`:           "isn't a setting",
		`{"max_turns":0}`:                      "positive",
		`{"display":99}`:                       "no display 99",
		`{"base_url":"file:///x"}`:             "valid URL",
		`{"provider":"gemini"}`:                "openai or claude",
		`{"apps":["Notes","Nonsense"]}`:        "No app named",
		`{"apps":[" "]}`:                       "needs a name",
		`{"base_url":"http://127.0.0.1:1/v1"}`: "Couldn't connect",
	} {
		if err := set(settings, change); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", change, err)
		}
	}
	if _, changed := settings.take(); changed || !reflect.DeepEqual(settings.settings(), before) {
		t.Errorf("something changed: %+v", settings.settings())
	}
	// Both at once is fine.
	if err := set(settings, `{"local":true,"model":"gemma"}`); err != nil {
		t.Error(err)
	}
	if err := set(settings, `{"model":"big-cloud"}`); err == nil {
		t.Error("switched to the cloud in spite of local")
	}
}

func TestOtherModesHaveFewerSettings(t *testing.T) {
	for mode, allowed := range map[control.Mode]map[string]bool{
		control.MCP:    {`{"images":false}`: true, `{"display":0,"apps":["Notes"]}`: true, `{"model":"x"}`: false, `{"microphone":true}`: false, `{"speak":true}`: false},
		control.Direct: {`{"images":false}`: false, `{"apps":["Notes"]}`: true, `{"local":true}`: false, `{"effort":"low"}`: false},
	} {
		for change, want := range allowed {
			settings := startLive(t, mode, "gemma")
			if err := set(settings, change); (err == nil) != want {
				t.Errorf("%s, %s: %v", mode, change, err)
			}
		}
	}
}

func TestChangesWaitForTheTask(t *testing.T) {
	settings := startLive(t, control.Run, "gemma")
	settings.session.Add("something")
	settings.session.Next()
	if err := set(settings, `{"max_turns":3}`); err != nil || !settings.State().Waiting {
		t.Errorf("should wait: %v", err)
	}
	settings.session.Done()
	if settings.State().Waiting {
		t.Error("nothing to wait for any more")
	}
}

func TestSteering(t *testing.T) {
	settings, halted := startLive(t, control.Run, "gemma"), false
	settings.halt = func() { halted = true }
	if err := settings.Do("pause"); err != nil || !settings.State().Paused {
		t.Error("not paused")
	}
	if err := settings.Do("resume"); err != nil || settings.State().Paused {
		t.Error("not resumed")
	}
	if err := settings.Do("stop"); err != nil || !halted {
		t.Error("not stopped")
	}
	if settings.Do("delete everything") == nil {
		t.Error("made up an action")
	}
}

type fakeKeychain struct{ value string }

func (f *fakeKeychain) Exists() bool            { return f.value != "" }
func (f *fakeKeychain) Read() (string, error)   { return f.value, nil }
func (f *fakeKeychain) Save(value string) error { f.value = value; return nil }

func TestSavingAKey(t *testing.T) {
	for _, name := range []string{"TOOLAZY_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		t.Setenv(name, "")
	}
	settings, keychain := startLive(t, control.Run, "gemma"), &fakeKeychain{}
	save := func(key string) error { return settings.SaveKey(context.Background(), key) }
	if save("sk-1") == nil || settings.State().Key != "" {
		t.Error("saved a key without a use for one")
	}
	settings.key = &claudeKey{keychain: keychain, check: func(_ context.Context, key string) error {
		if key == "bad" {
			return errors.New("not accepted")
		}
		return nil
	}}
	defer func(before func() (string, error)) { provider.SavedKey = before }(provider.SavedKey)
	provider.SavedKey = settings.key.read

	if err := save("bad"); err == nil || keychain.value != "" || settings.State().Key != control.NoKey {
		t.Errorf("a bad key: %v, saved %q", err, keychain.value)
	}
	if err := save(" sk-1\n"); err != nil || keychain.value != "sk-1" || settings.State().Key != control.SavedKey {
		t.Errorf("a good key: %v, saved %q", err, keychain.value)
	}
	if _, changed := settings.take(); changed {
		t.Error("another server has nothing to do with it")
	}

	if err := set(settings, `{"provider":"claude","base_url":"https://api.anthropic.com","model":"claude-opus-5-5"}`); err != nil {
		t.Fatal(err)
	}
	before, _ := settings.take()
	if save("") == nil || keychain.value != "sk-1" {
		t.Error("removed the key in use")
	}
	if err := save("sk-2"); err != nil {
		t.Fatal(err)
	}
	if now, changed := settings.take(); !changed || now.chat == before.chat || now.model != "claude-opus-5-5" {
		t.Error("goes on with the old key")
	}
	folder := t.TempDir()
	if err := remember(folder, settings.settings()); err != nil {
		t.Fatal(err)
	}
	state, _ := json.Marshal(settings.State())
	file, _ := os.ReadFile(filepath.Join(folder, settingsFile))
	if strings.Contains(string(state)+string(file), "sk-") {
		t.Error("the key got out")
	}

	if err := set(settings, `{"provider":"openai","base_url":"`+models(t)+`","model":"gemma"}`); err != nil {
		t.Fatal(err)
	}
	if err := save(""); err != nil || keychain.value != "" || settings.State().Key != control.NoKey {
		t.Errorf("not removed: %v", err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "other")
	if save("sk-3") == nil || settings.State().Key != control.EnvironmentKey {
		t.Error("saved a key that wouldn't be used")
	}
}

// TestQuit stops the task and the camera, and then ends TooLazy, in every mode.
func TestQuit(t *testing.T) {
	for _, mode := range []control.Mode{control.Run, control.Direct, control.MCP} {
		settings := startLive(t, mode, "gemma")
		quit, off := 0, 0
		settings.quit = func() { quit++ }
		if mode != control.MCP {
			settings.byHand = &handSwitch{stop: func() { off++ }}
		}
		settings.session.Add("a long task")
		ctx, _, _ := settings.session.Next()
		if err := settings.Do("quit"); err != nil || quit != 1 || ctx.Err() == nil || (off == 1) != (mode != control.MCP) {
			t.Errorf("%s: %v, quit %d times, task %v, camera off %d times", mode, err, quit, ctx.Err(), off)
		}
	}
}

func TestSpeakingAndListening(t *testing.T) {
	settings := startLive(t, control.Run, "gemma")
	settings.voice = &voice.Voice{Ear: &voicetest.Ear{}, Mouth: &voicetest.Mouth{}, Session: settings.session, OnScreenOnly: true}
	settings.audio = &voice.Local{ListenOnly: true}
	if err := set(settings, `{"speak":true}`); err != nil || !settings.settings().Speak {
		t.Fatalf("speak: %v", err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		settings.voice.Say("Hello.")
		if settings.voice.Mouth.Saying() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still doesn't speak")
		}
	}
}

// MARK: Remembered settings

func TestRememberedSettings(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "TooLazy")
	opened, _ := parseCommand(whenOpened)
	if got, err := remembered(folder, opened); err != nil || !reflect.DeepEqual(got, opened) {
		t.Errorf("without a file: %+v, %v", got, err)
	}
	settings := settingsOf(opened)
	settings.Model, settings.Local, settings.Effort, settings.MaxTurns, settings.Apps = "gemma", true, "low", 9, []string{"Notes"}
	settings.PermissionMode = desktop.Strict
	settings.Microphone = false
	if err := remember(folder, settings); err != nil {
		t.Fatal(err)
	}
	got, err := remembered(folder, opened)
	if err != nil || got.options.PermissionMode != desktop.Strict || !got.local || got.effort != "low" || got.maxTurns != 9 || !reflect.DeepEqual(got.options.Apps, []string{"Notes"}) {
		t.Errorf("got %+v, %v", got, err)
	}
	if got.model != "" || !got.voice {
		t.Errorf("it should ask for a model and listen: %+v", got)
	}
	info, err := os.Stat(filepath.Join(folder, settingsFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others can read it: %v, %v", info, err)
	}
	for _, broken := range []string{"{", `{"provider":"gemini"}`, `{"max_turns":-1}`} {
		os.WriteFile(filepath.Join(folder, settingsFile), []byte(broken), 0o600)
		if got, err := remembered(folder, opened); err == nil || !reflect.DeepEqual(got, opened) {
			t.Errorf("%s: %+v, %v", broken, got, err)
		}
	}
}

func TestPermissionModeChanges(t *testing.T) {
	for _, mode := range []control.Mode{control.Run, control.Direct, control.MCP} {
		l := startLive(t, mode, "gemma")
		for _, value := range []string{desktop.Strict, desktop.Autonomous, desktop.Balanced} {
			if err := set(l, `{"permission_mode":"`+value+`"}`); err != nil {
				t.Fatal(err)
			}
			now, changed := l.take()
			if !changed || now.options.PermissionMode != value || l.settings().PermissionMode != value {
				t.Fatalf("%s failed to apply %s", mode, value)
			}
		}
		if set(l, `{"permission_mode":"invalid"}`) == nil {
			t.Error("accepted bad mode")
		}
	}
}
