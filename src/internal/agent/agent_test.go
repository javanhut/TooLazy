//go:build darwin

package agent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"toolazy/src/internal/provider"
	"toolazy/src/internal/provider/providertest"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

const (
	toolCallReply = `{"choices":[{"message":{"role":"assistant","extra":"keep","tool_calls":[{"id":"c1","type":"function","function":{"name":"see","arguments":"{\"image\":true}"}}]}}]}`
	doneReply     = `{"choices":[{"message":{"role":"assistant","content":"Done"}}]}`
)

type reply struct {
	status int
	body   string
}

// fakeModel is an agent talking to a server that replays canned replies, and the
// requests it has received.
func fakeModel(t *testing.T, maxTurns int, call tool.Caller, replies ...reply) (*Agent, *[]map[string]any) {
	t.Helper()
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("unexpected request: %s %v", r.URL, r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		decoded, err := wire.Decode(body)
		if err != nil || len(requests) >= len(replies) {
			t.Errorf("request %d: %v", len(requests)+1, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		next := replies[len(requests)]
		requests = append(requests, decoded.(map[string]any))
		w.WriteHeader(next.status)
		io.WriteString(w, next.body)
	}))
	t.Cleanup(server.Close)
	count := new(int)
	chat := provider.NewOpenAI(server.URL+"/v1/", "m", "k", "", count)
	return New(chat, "m", count, maxTurns, call), &requests
}

func screenshot(string, map[string]any) tool.Result {
	return tool.Result{Text: "1. Clicked\n\nFront app: X", JPEG: []byte{1, 2, 3}}
}

func TestAgentRunsToolsAndRetries(t *testing.T) {
	call := func(name string, arguments map[string]any) tool.Result {
		if name != "see" || arguments["image"] != true {
			t.Errorf("called %s %v", name, arguments)
		}
		return screenshot(name, arguments)
	}
	agent, requests := fakeModel(t, 20, call, reply{429, "slow down"}, reply{200, toolCallReply}, reply{200, doneReply})
	if text, err := agent.Run(context.Background(), "look"); text != "Done" || err != nil {
		t.Fatalf("got %q, %v", text, err)
	}
	messages := (*requests)[2]["messages"].([]any)
	var roles []string
	for _, message := range messages {
		roles = append(roles, message.(map[string]any)["role"].(string))
	}
	if got := strings.Join(roles, " "); got != "system user assistant tool user" {
		t.Fatalf("roles: %s", got)
	}
	if messages[2].(map[string]any)["extra"] != "keep" {
		t.Error("the assistant's extra fields were lost")
	}
	if messages[3].(map[string]any)["tool_call_id"] != "c1" {
		t.Error("the tool result doesn't name its call")
	}
	image := messages[4].(map[string]any)["content"].([]any)[1].(map[string]any)["image_url"].(map[string]any)["url"]
	if image != "data:image/jpeg;base64,AQID" {
		t.Errorf("image: %v", image)
	}
}

func TestAgentDropsOldScreensButKeepsWhatHappened(t *testing.T) {
	var replies []reply
	for range 6 {
		replies = append(replies, reply{200, toolCallReply})
	}
	agent, requests := fakeModel(t, 20, screenshot, append(replies, reply{200, doneReply})...)
	if _, err := agent.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	var results []string
	pictures := 0
	for _, sent := range (*requests)[6]["messages"].([]any) {
		message := sent.(map[string]any)
		if message["role"] == "tool" {
			results = append(results, message["content"].(string))
		}
		if _, ok := message["content"].([]any); ok {
			pictures++
		}
	}
	if results[0] != "1. Clicked\n(old screen removed)" || results[5] != "1. Clicked\n\nFront app: X" {
		t.Errorf("results: %q", results)
	}
	if pictures != 2 {
		t.Errorf("kept %d pictures", pictures)
	}
}

func TestAgentRunsNothingOnBadArguments(t *testing.T) {
	for _, bad := range []string{`{oops`, `{} trailing`} {
		call := func(string, map[string]any) tool.Result {
			t.Errorf("ran a tool for %s", bad)
			return tool.Result{}
		}
		body := strings.Replace(toolCallReply, `{\"image\":true}`, bad, 1)
		agent, _ := fakeModel(t, 20, call, reply{200, body}, reply{200, doneReply})
		if text, err := agent.Run(context.Background(), "go"); text != "Done" || err != nil {
			t.Errorf("got %q, %v", text, err)
		}
	}
}

func TestAgentFailures(t *testing.T) {
	for name, replies := range map[string][]reply{
		"unauthorized":   {{401, "bad key"}},
		"not an object":  {{200, "[]"}},
		"no choices":     {{200, "{}"}},
		"too many turns": {{200, toolCallReply}, {200, toolCallReply}},
	} {
		agent, _ := fakeModel(t, 2, screenshot, replies...)
		if text, err := agent.Run(context.Background(), "go"); err == nil {
			t.Errorf("%s: got %q", name, text)
		}
	}
}

func TestAgentStopsMidTaskAndCanGoOn(t *testing.T) {
	two := strings.Replace(toolCallReply, `"tool_calls":[`, `"tool_calls":[{"id":"c0","type":"function","function":{"name":"see","arguments":""}},`, 1)
	ctx, stop := context.WithCancel(context.Background())
	calls := 0
	call := func(name string, arguments map[string]any) tool.Result {
		calls++
		stop()
		return screenshot(name, arguments)
	}
	agent, requests := fakeModel(t, 20, call, reply{200, two}, reply{200, doneReply})
	if _, err := agent.Run(ctx, "go"); err != errStopped || agent.Last.Outcome != "stopped" {
		t.Fatalf("got %v, %+v", err, agent.Last)
	}
	if calls != 1 {
		t.Errorf("ran %d calls after being stopped", calls-1)
	}
	if text, err := agent.Run(context.Background(), "something else"); text != "Done" || err != nil {
		t.Fatalf("got %q, %v", text, err)
	}
	answered := map[any]bool{}
	for _, message := range (*requests)[1]["messages"].([]any) {
		if id := message.(map[string]any)["tool_call_id"]; id != nil {
			answered[id] = true
		}
	}
	if !answered["c0"] || !answered["c1"] {
		t.Errorf("a tool call was left without an answer: %v", answered)
	}
}

func TestAgentHearsNotesAndMeasures(t *testing.T) {
	session := session.New(nil)
	session.Add("go")
	ctx, task, _ := session.Next()
	call := func(string, map[string]any) tool.Result {
		session.Say("the blue one")
		return tool.Result{Text: "no", IsError: true}
	}
	agent, requests := fakeModel(t, 20, call, reply{200, toolCallReply}, reply{200, doneReply})
	agent.Session = session
	if _, err := agent.Run(ctx, task); err != nil {
		t.Fatal(err)
	}
	messages := (*requests)[1]["messages"].([]any)
	if last := messages[len(messages)-1].(map[string]any); last["role"] != "user" || last["content"] != "the blue one" {
		t.Errorf("last message: %v", last)
	}
	if m := agent.Last; m.Outcome != "finished" || m.ModelCalls != 2 || m.ToolCalls != 1 || m.ToolFailures != 1 || m.Seconds <= 0 {
		t.Errorf("metrics: %+v", m)
	}
}

func TestBrokenRepliesRunNothing(t *testing.T) {
	cut := func(text string) string { return text[:strings.LastIndex(text, "data:")/2] }
	// Everything the tool call needs arrived, but not that it's complete.
	unfinished := func(text, ending string) string {
		return text[:strings.LastIndex(text[:strings.Index(text, ending)], "data:")]
	}
	for name, test := range map[string]struct{ provider, kind, answer, want string }{
		"stream cut off":        {provider.OpenAI, "text/event-stream", cut(providertest.StreamedCall("act", providertest.DoIt)), ""},
		"Claude cut off":        {provider.Claude, "text/event-stream", cut(providertest.ClaudeCall("act", providertest.DoIt)), ""},
		"call without an end":   {provider.OpenAI, "text/event-stream", unfinished(providertest.StreamedCall("act", providertest.DoIt), "finish_reason"), "broke off"},
		"Claude without an end": {provider.Claude, "text/event-stream", unfinished(providertest.ClaudeCall("act", providertest.DoIt), "message_delta"), "broke off"},
		"error in the stream":   {provider.OpenAI, "text/event-stream", providertest.Events(`{"error":{"message":"overloaded"}}`), "overloaded"},
		"Claude declines":       {provider.Claude, "text/event-stream", providertest.Events(`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_details":{"category":"cyber"}}}`, `{"type":"message_stop"}`), "cyber"},
		"delta without a block": {provider.Claude, "text/event-stream", providertest.Events(`{"type":"content_block_delta"}`), "format"},
		"answer cut short":      {provider.OpenAI, "text/event-stream", providertest.Events(`{"choices":[{"delta":{"content":"I will"},"finish_reason":"length"}]}`, "[DONE]"), "ran out of room"},
		"only thinking":         {provider.OpenAI, "text/event-stream", providertest.Events(`{"choices":[{"delta":{"reasoning":"hm"},"finish_reason":"length"}]}`, "[DONE]"), "ran out of room"},
		"whole, cut short":      {provider.OpenAI, "application/json", `{"choices":[{"message":{"role":"assistant","content":"I will"},"finish_reason":"length"}]}`, "ran out of room"},
		"Claude cut short":      {provider.Claude, "text/event-stream", strings.Replace(providertest.ClaudeText("I will"), "end_turn", "max_tokens", 1), "ran out of room"},
		"a call as plain text":  {provider.OpenAI, "text/event-stream", providertest.StreamedText(`<tool_call>{"name":"act","arguments":{}}</tool_call>`), "--jinja"},
		"a call as bare JSON":   {provider.OpenAI, "text/event-stream", providertest.StreamedText(`{"name":"act","parameters":{}}`), "--jinja"},
	} {
		server := providertest.Script(t, test.kind, test.answer)
		requests := 0
		chat, err := provider.New(test.provider, server.URL, "m", "", &requests)
		if err != nil {
			t.Fatal(err)
		}
		agent := New(chat, "m", &requests, 3, func(string, map[string]any) tool.Result {
			t.Errorf("%s: ran a tool", name)
			return tool.Result{}
		})
		if text, err := agent.Run(context.Background(), "go"); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got %q, %v", name, text, err)
		}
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
