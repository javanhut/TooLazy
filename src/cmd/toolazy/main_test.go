//go:build darwin

package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"toolazy/src/internal/desktop"
	"toolazy/src/internal/provider"
	"toolazy/src/internal/provider/providertest"
	"toolazy/src/internal/session"
)

// TestWhereAModelRuns covers what decides whether --local accepts a model, and
// whether it gets pictures.
func TestWhereAModelRuns(t *testing.T) {
	for name, test := range map[string]struct {
		show, props string
		locality    provider.Locality
		images      bool
		fails       bool
	}{
		"Ollama, local, sees":     {show: `{"details":{"format":"gguf"},"capabilities":["completion","tools","vision"]}`, locality: provider.OnThisMac, images: true},
		"Ollama, local, blind":    {show: `{"details":{"format":"gguf"},"capabilities":["completion","tools"]}`, locality: provider.OnThisMac},
		"Ollama, without tools":   {show: `{"details":{"format":"gguf"},"capabilities":["completion"]}`, locality: provider.OnThisMac, fails: true},
		"Ollama's cloud":          {show: `{"remote_host":"https://ollama.com:443","remote_model":"kimi","capabilities":["tools"]}`, locality: provider.Elsewhere},
		"llama.cpp, blind":        {props: `{"model_path":"/m.gguf","build_info":"b1","modalities":{"vision":false}}`, locality: provider.OnThisMac},
		"llama.cpp, sees":         {props: `{"model_path":"/m.gguf","build_info":"b1","modalities":{"vision":true}}`, locality: provider.OnThisMac, images: true},
		"something else, unknown": {locality: provider.Unproven, images: true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			answer := map[string]string{"/api/show": test.show, "/props": test.props}[r.URL.Path]
			if answer == "" {
				w.WriteHeader(http.StatusNotFound)
			}
			io.WriteString(w, answer)
		}))
		home := provider.ResidenceOf(context.Background(), server.URL+"/v1", "m")
		images, err := home.Suits("m")
		if home.Locality != test.locality || images != test.images || (err != nil) != test.fails {
			t.Errorf("%s: %+v, images %v, %v", name, home, images, err)
		}
		parsed := command{provider: provider.OpenAI, baseURL: server.URL + "/v1", model: "m", local: true, options: desktop.Options{Images: true}}
		if err := settle(context.Background(), &parsed); (err == nil) != (test.locality == provider.OnThisMac && !test.fails) {
			t.Errorf("%s: --local gave %v", name, err)
		}
		server.Close()
	}
	unnamed := providertest.Script(t, "application/json", `{"details":{"format":""},"capabilities":["tools","vision"]}`)
	if home := provider.ResidenceOf(context.Background(), unnamed.URL, "big:cloud"); home.Locality != provider.Elsewhere || len(home.Abilities) != 2 {
		t.Errorf("a cloud model that doesn't say so: %+v", home)
	}
	if home := provider.ResidenceOf(context.Background(), "https://api.example.com/v1", "m"); home.Locality != provider.Elsewhere {
		t.Errorf("a server elsewhere: %+v", home)
	}
}

// TestGridTurnsItselfOn covers a Qwen model under another name.
func TestGridTurnsItselfOn(t *testing.T) {
	for family, want := range map[string]bool{"qwen35": true, "gemma4": false} {
		server := providertest.Script(t, "application/json", `{"details":{"format":"gguf","family":"`+family+`"},"capabilities":["tools","vision"]}`)
		parsed := command{provider: provider.OpenAI, baseURL: server.URL + "/v1", model: "my-helper:16k", local: true}
		if err := settle(context.Background(), &parsed); err != nil || parsed.options.Grid != want {
			t.Errorf("%s: grid %v, %v", family, parsed.options.Grid, err)
		}
	}
}

// TestPrepareForgetsTheLastModel checks that options that suited one model don't
// stick to the next.
func TestPrepareForgetsTheLastModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "qwen") {
			io.WriteString(w, `{"details":{"format":"gguf","family":"qwen35"},"capabilities":["tools"]}`)
		} else {
			io.WriteString(w, `{"details":{"format":"gguf","family":"gemma4"},"capabilities":["tools","vision"]}`)
		}
	}))
	defer server.Close()
	asked := command{provider: provider.OpenAI, baseURL: server.URL + "/v1", local: true, options: desktop.Options{Images: true}}
	for _, test := range []struct {
		model        string
		images, grid bool
	}{{"qwen", false, true}, {"gemma", true, false}} {
		got, err := prepare(context.Background(), asked, test.model, new(int))
		if err != nil || got.model != test.model || got.options.Images != test.images || got.options.Grid != test.grid || got.where == "" {
			t.Errorf("%s: %+v, %v", test.model, got, err)
		}
	}
}

// TestOpenedApp covers the app opened from Finder: any model, but thinking is only
// turned off on this Mac.
func TestOpenedApp(t *testing.T) {
	opened, err := parseCommand(whenOpened)
	if err != nil || opened.name != "run" || !opened.voice || opened.local || opened.model != "" {
		t.Fatalf("got %+v, %v", opened, err)
	}
	opened.opened = true
	for show, want := range map[string]string{
		`{"details":{"format":"gguf"},"capabilities":["tools"]}`:            "none",
		`{"remote_host":"https://ollama.com:443","capabilities":["tools"]}`: "",
	} {
		server := providertest.Script(t, "application/json", show)
		opened.baseURL = server.URL + "/v1"
		got, err := prepare(context.Background(), opened, "m", new(int))
		if err != nil || got.effort != want || got.away != (want == "") {
			t.Errorf("%s: %+v, %v", show, got, err)
		}
	}
}

// A server that isn't running is the problem to report, not where its model runs.
func TestServerThatIsDown(t *testing.T) {
	server := httptest.NewServer(nil)
	server.Close()
	parsed := command{provider: provider.OpenAI, baseURL: server.URL + "/v1", model: "m", local: true}
	host := strings.TrimPrefix(server.URL, "http://")
	if err := settle(context.Background(), &parsed); err == nil || !strings.Contains(err.Error(), "Couldn't connect to the model server at "+host) {
		t.Errorf("at the start: %v", err)
	}
	chat, err := provider.New(parsed.provider, parsed.baseURL, parsed.model, "", new(int))
	if err != nil {
		t.Fatal(err)
	}
	chat.Say("hello")
	if _, err := chat.Reply(context.Background(), func(string) {}); err == nil || !strings.Contains(err.Error(), "Couldn't connect") {
		t.Errorf("later: %v", err)
	}
}

func TestChatLines(t *testing.T) {
	session := session.New(nil)
	for _, line := range []string{"make a note", "then close it", "/pause"} {
		chatLine(session, line)
	}
	if got := chatLine(session, "/queue"); got != "1. make a note\n2. then close it" {
		t.Errorf("queue: %q", got)
	}
	if session.Check() == nil {
		t.Error("/pause did nothing")
	}
	chatLine(session, "/resume")
	if got := chatLine(session, "/nonsense"); got != chatHelp || len(session.Waiting()) != 2 {
		t.Errorf("an unknown command became a task: %q", session.Waiting())
	}
	chatLine(session, "/clear")
	if len(session.Waiting()) != 0 {
		t.Error("/clear did nothing")
	}
}

func TestReadTasks(t *testing.T) {
	session := session.New(nil)
	readTasks(session, strings.NewReader("one\ntwo\nthree"), true)
	for _, want := range []string{"one", "two", "three"} {
		if _, task, ok := session.Next(); !ok || task != want {
			t.Errorf("got %q, want %q", task, want)
		}
		session.Done()
	}
	if _, task, ok := session.Next(); ok {
		t.Errorf("made up a task: %q", task)
	}
}

// MARK: Command line

func TestParseCommand(t *testing.T) {
	got, err := parseCommand(strings.Fields("run --model m --app TextEdit --app Notes --grid --no-images --max-turns 3 --base-url https://x.test/v1 make a note"))
	want := command{
		name: "run", options: desktop.Options{PermissionMode: desktop.Balanced, Apps: []string{"TextEdit", "Notes"}, Grid: true},
		provider: provider.OpenAI, model: "m", baseURL: "https://x.test/v1", maxTurns: 3, task: "make a note",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, line := range []string{
		"bogus", "run --model", "see --what", "run --model m --max-turns 0", "run --model m --base-url ftp://x", "run --model m --base-url x",
		"run --model m --provider gemini", "mcp --local", "see --speak",
	} {
		if got, err := parseCommand(strings.Fields(line)); err == nil {
			t.Errorf("%s: accepted as %+v", line, got)
		}
	}
}

func TestHelpAfterACommand(t *testing.T) {
	for line, want := range map[string]string{"run --help": "help", "doctor -h": "help", "run explain ls -h": "run"} {
		if got, err := parseCommand(strings.Fields(line)); err != nil || got.name != want {
			t.Errorf("%s: got %+v, %v", line, got, err)
		}
	}
}

func TestRunWithoutModelUsesPicker(t *testing.T) {
	for _, line := range []string{"run", "run hi", "run --provider claude", "run --provider claude --base-url http://localhost:1"} {
		got, err := parseCommand(strings.Fields(line))
		if err != nil || got.model != "" || got.baseURL == "" {
			t.Errorf("%s: expected model selection, got %+v, %v", line, got, err)
		}
	}
}
