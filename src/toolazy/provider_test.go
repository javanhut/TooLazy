package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

// scripted is a model server that gives canned answers, one per request, and keeps
// the requests.
type scripted struct {
	*httptest.Server
	requests []map[string]any
	headers  []http.Header
}

func script(t *testing.T, kind string, answers ...string) *scripted {
	t.Helper()
	server := &scripted{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		decoded, err := decode(body)
		if err != nil || len(server.requests) >= len(answers) {
			t.Errorf("unexpected request %d: %v", len(server.requests)+1, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answer := answers[len(server.requests)]
		server.requests = append(server.requests, decoded.(map[string]any))
		server.headers = append(server.headers, r.Header)
		w.Header().Set("Content-Type", kind)
		io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	return server
}

func events(lines ...string) string { return "data: " + strings.Join(lines, "\n\ndata: ") + "\n\n" }

// The same two tool calls and goodbye, in each format models answer in.
const (
	doIt = `{"steps":[{"do":"click","id":1}],"image":true}`
	draw = `{"shapes":[{"shape":"circle","id":2,"label":"Then here"},{"shape":"note","id":2,"label":"Send it"}],"seconds":60}`
)

func quoted(text string) string { data, _ := encode(text); return string(data) }

func wholeCall(name, arguments string) string {
	return fmt.Sprintf(`{"choices":[{"message":{"role":"assistant","reasoning_content":"hm","tool_calls":[{"id":"c","type":"function","function":{"name":%q,"arguments":%s}}]}}]}`, name, quoted(arguments))
}

func streamedCall(name, arguments string) string {
	half := len(arguments) / 2
	return events(
		`{"choices":[{"delta":{"role":"assistant","reasoning_content":"h"}}]}`, `{"choices":[{"delta":{"reasoning_content":"m"}}]}`,
		fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","type":"function","function":{"name":%q,"arguments":""}}]}}]}`, name),
		fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":%s}}]}}]}`, quoted(arguments[:half])),
		fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":%s}}]}}]}`, quoted(arguments[half:])),
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, "[DONE]")
}

func claudeCall(name, arguments string) string {
	half := len(arguments) / 2
	return events(
		`{"type":"message_start","message":{}}`, `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"s1"}}`, `{"type":"content_block_stop","index":0}`,
		fmt.Sprintf(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"c","name":%q,"input":{}}}`, name),
		fmt.Sprintf(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":%s}}`, quoted(arguments[:half])),
		fmt.Sprintf(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":%s}}`, quoted(arguments[half:])),
		`{"type":"content_block_stop","index":1}`, `{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`, `{"type":"message_stop"}`)
}

func claudeText(text string) string {
	return events(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%s}}`, quoted(text)),
		`{"type":"content_block_stop","index":0}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`, `{"type":"message_stop"}`)
}

func streamedText(text string) string {
	half := len(text) / 2
	return events(fmt.Sprintf(`{"choices":[{"delta":{"content":%s}}]}`, quoted(text[:half])),
		fmt.Sprintf(`{"choices":[{"delta":{"content":%s},"finish_reason":"stop"}]}`, quoted(text[half:])), "[DONE]")
}

// TestEveryModelFormatDrivesTheMac takes each kind of server all the way: what the
// model answers has to end in a real click on the (simulated) Mac, with the paw
// beside the pointer, and in drawings that follow their subject and go away.
func TestEveryModelFormatDrivesTheMac(t *testing.T) {
	for name, test := range map[string]struct {
		provider, kind string
		call           func(name, arguments string) string
		text           func(string) string
	}{
		"OpenAI's format, streamed": {openAI, "text/event-stream", streamedCall, streamedText},
		"OpenAI's format, whole": {openAI, "application/json", wholeCall, func(text string) string {
			return `{"choices":[{"message":{"role":"assistant","content":` + quoted(text) + `}}]}`
		}},
		"Claude": {claude, "text/event-stream", claudeCall, claudeText},
	} {
		t.Run(name, func(t *testing.T) {
			server := script(t, test.kind, test.call("act", doIt), test.call("show", draw), test.call("show", `{"shapes":[]}`), test.text("All done. Anything else?"))
			fake := newFake()
			fake.frame = nil
			desktop := bench(t, fake, Options{Images: true})
			requests := 0
			chat, err := newChat(command{provider: test.provider, baseURL: server.URL + "/v1", model: "any-model:8b"}, &requests)
			if err != nil {
				t.Fatal(err)
			}
			var drawn []mac.Mark
			var notes []mac.Mark
			agent := newAgent(chat, "any-model:8b", &requests, 10, func(name string, arguments map[string]any) ToolResult {
				result := callTool(desktop, name, arguments)
				if name == "show" && len(fake.notes) > 0 {
					notes = fake.notes
					fake.now[sendButton] = mac.Info{Role: "AXButton", Label: "Send", Frame: mac.Rect{X: 300, Y: 400, W: 60, H: 20}, Enabled: true}
					desktop.marks.mu.Lock()
					desktop.marks.step(time.Now())
					drawn = desktop.marks.shown
					desktop.marks.mu.Unlock()
				}
				return result
			})
			mouth := &fakeMouth{}
			agent.speaker = &Voice{ear: &fakeEar{}, mouth: mouth, session: newSession(nil), aloudAlways: true}
			text, err := agent.Run(context.Background(), "press Open, then show me Send")
			if err != nil || !strings.Contains(text, "All done.") {
				t.Fatalf("got %q, %v", text, err)
			}
			if got := fake.did("click"); len(got) != 1 || got[0] != "click {130 110}" {
				t.Errorf("clicked %q", got)
			}
			if want := []string{"at {130 110} after move {130 110}", "clicks {130 110} after click {130 110}"}; !reflect.DeepEqual(fake.paw, want) {
				t.Errorf("the paw showed %q", fake.paw)
			}
			if len(drawn) != 1 || drawn[0].Kind != mac.Circle || drawn[0].Area != (mac.Rect{X: 300, Y: 400, W: 60, H: 20}) {
				t.Errorf("the circle didn't follow the button: %+v", drawn)
			}
			if len(notes) != 1 || notes[0].Label != "Send it" || notes[0].Area.X != 200+60+12 || notes[0].Area.Y != 100 {
				t.Errorf("the note is at %+v", notes)
			}
			if last := fake.marks[len(fake.marks)-1]; len(last) != 0 || len(fake.notes) != 0 || fake.let == 0 {
				t.Errorf("left behind: %+v, %+v", last, fake.notes)
			}
			if got := mouth.all(); !reflect.DeepEqual(got, []string{"All done.", "Anything else?"}) {
				t.Errorf("said %q", got)
			}
			sent, _ := encode(server.requests[1])
			if server.requests[0]["model"] != "any-model:8b" || !strings.Contains(string(sent), "Clicked") || !strings.Contains(string(sent), "/9j/") {
				t.Errorf("the model wasn't told what happened, with a picture: %.300s", sent)
			}
			if thought := map[string]string{openAI: `"reasoning_content":"hm"`, claude: `"signature":"s1"`}[test.provider]; !strings.Contains(string(sent), thought) {
				t.Errorf("its thinking wasn't sent back: %.600s", sent)
			}
		})
	}
}

func TestBrokenRepliesRunNothing(t *testing.T) {
	cut := func(text string) string { return text[:strings.LastIndex(text, "data:")/2] }
	for name, test := range map[string]struct{ provider, kind, answer, want string }{
		"stream cut off":        {openAI, "text/event-stream", cut(streamedCall("act", doIt)), ""},
		"Claude cut off":        {claude, "text/event-stream", cut(claudeCall("act", doIt)), ""},
		"error in the stream":   {openAI, "text/event-stream", events(`{"error":{"message":"overloaded"}}`), "overloaded"},
		"Claude declines":       {claude, "text/event-stream", events(`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"category":"cyber"}}}`, `{"type":"message_stop"}`), "cyber"},
		"delta without a block": {claude, "text/event-stream", events(`{"type":"content_block_delta"}`), "format"},
		"a call as plain text":  {openAI, "text/event-stream", streamedText(`<tool_call>{"name":"act","arguments":{}}</tool_call>`), "--jinja"},
		"a call as bare JSON":   {openAI, "text/event-stream", streamedText(`{"name":"act","parameters":{}}`), "--jinja"},
	} {
		server := script(t, test.kind, test.answer)
		requests := 0
		chat, err := newChat(command{provider: test.provider, baseURL: server.URL, model: "m"}, &requests)
		if err != nil {
			t.Fatal(err)
		}
		agent := newAgent(chat, "m", &requests, 3, func(string, map[string]any) ToolResult {
			t.Errorf("%s: ran a tool", name)
			return ToolResult{}
		})
		if text, err := agent.Run(context.Background(), "go"); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %q, %v", name, text, err)
		}
	}
}

// TestWhereAModelRuns covers what decides whether --local accepts a model, and
// whether it gets pictures.
func TestWhereAModelRuns(t *testing.T) {
	for name, test := range map[string]struct {
		show, props string
		locality    locality
		images      bool
		fails       bool
	}{
		"Ollama, local, sees":     {show: `{"details":{"format":"gguf"},"capabilities":["completion","tools","vision"]}`, locality: onThisMac, images: true},
		"Ollama, local, blind":    {show: `{"details":{"format":"gguf"},"capabilities":["completion","tools"]}`, locality: onThisMac},
		"Ollama, without tools":   {show: `{"details":{"format":"gguf"},"capabilities":["completion"]}`, locality: onThisMac, fails: true},
		"Ollama's cloud":          {show: `{"remote_host":"https://ollama.com:443","remote_model":"kimi","capabilities":["tools"]}`, locality: elsewhere},
		"llama.cpp, blind":        {props: `{"model_path":"/m.gguf","build_info":"b1","modalities":{"vision":false}}`, locality: onThisMac},
		"llama.cpp, sees":         {props: `{"model_path":"/m.gguf","build_info":"b1","modalities":{"vision":true}}`, locality: onThisMac, images: true},
		"something else, unknown": {locality: unproven, images: true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			answer := map[string]string{"/api/show": test.show, "/props": test.props}[r.URL.Path]
			if answer == "" {
				w.WriteHeader(http.StatusNotFound)
			}
			io.WriteString(w, answer)
		}))
		home := residenceOf(context.Background(), server.URL+"/v1", "m")
		images, err := home.suits("m")
		if home.locality != test.locality || images != test.images || (err != nil) != test.fails {
			t.Errorf("%s: %+v, images %v, %v", name, home, images, err)
		}
		parsed := command{provider: openAI, baseURL: server.URL + "/v1", model: "m", local: true, options: Options{Images: true}}
		if err := settle(context.Background(), &parsed); (err == nil) != (test.locality == onThisMac && !test.fails) {
			t.Errorf("%s: --local gave %v", name, err)
		}
		server.Close()
	}
	unnamed := script(t, "application/json", `{"details":{"format":""},"capabilities":["tools","vision"]}`)
	if home := residenceOf(context.Background(), unnamed.URL, "big:cloud"); home.locality != elsewhere || len(home.abilities) != 2 {
		t.Errorf("a cloud model that doesn't say so: %+v", home)
	}
	if home := residenceOf(context.Background(), "https://api.example.com/v1", "m"); home.locality != elsewhere {
		t.Errorf("a server elsewhere: %+v", home)
	}
	if isLoopback("http://localhost.example.com") || !isLoopback("http://[::1]:1/v1") {
		t.Error("takes another host for this Mac, or the other way around")
	}
}

func TestClaudeSignIn(t *testing.T) {
	for _, name := range []string{"TOOLAZY_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		t.Setenv(name, "")
	}
	requests := 0
	official := command{provider: claude, baseURL: claudeURL, model: claudeModel}
	if _, err := newChat(official, &requests); err == nil || !strings.Contains(err.Error(), "ant auth login") {
		t.Errorf("without a sign-in: %v", err)
	}
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "token")
	chat, err := newChat(official, &requests)
	if err != nil || chat.(*claudeChat).server.header.Get("Authorization") != "Bearer token" {
		t.Errorf("with a token: %v", err)
	}
	request := chat.(*claudeChat).request()
	if request["fallbacks"] != "default" || request["temperature"] != nil || request["tool_choice"] != nil {
		t.Errorf("request: %v", request)
	}
	// A key for Anthropic must not go to any other server.
	server := script(t, "text/event-stream", claudeText("Hi."))
	chat, _ = newChat(command{provider: claude, baseURL: server.URL, model: "m"}, &requests)
	chat.Say("hello")
	if _, err := chat.Reply(context.Background(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	if server.headers[0].Get("Authorization") != "" || server.headers[0].Get("X-Api-Key") != "" || server.requests[0]["fallbacks"] != nil {
		t.Errorf("sent %v", server.headers[0])
	}
}

func TestRefusedRequestsSayWhatToDo(t *testing.T) {
	for problem, want := range map[string]string{"image_url is not supported": "--no-images", "this model does not support tools": "tool calling"} {
		agent, _ := fakeModel(t, 2, screenshot, reply{400, problem})
		if _, err := agent.Run(context.Background(), "go"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", problem, err)
		}
	}
}
