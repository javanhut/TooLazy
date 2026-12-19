package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
func fakeModel(t *testing.T, maxTurns int, call ToolCaller, replies ...reply) (*Agent, *[]map[string]any) {
	t.Helper()
	var requests []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("unexpected request: %s %v", r.URL, r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		decoded, err := decode(body)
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
	chat := newOpenAIChat(server.URL+"/v1/", "m", "k", "", count)
	chat.server.backoff = time.Millisecond
	return newAgent(chat, "m", count, maxTurns, call), &requests
}

func screenshot(string, map[string]any) ToolResult {
	return ToolResult{Text: "1. Clicked\n\nFront app: X", JPEG: []byte{1, 2, 3}}
}

func TestAgentRunsToolsAndRetries(t *testing.T) {
	call := func(name string, arguments map[string]any) ToolResult {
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
	agent, _ := fakeModel(t, 20, screenshot, append(replies, reply{200, doneReply})...)
	if _, err := agent.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	var results []string
	pictures := 0
	for _, message := range agent.chat.(*openAIChat).messages {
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
		call := func(string, map[string]any) ToolResult {
			t.Errorf("ran a tool for %s", bad)
			return ToolResult{}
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
	call := func(name string, arguments map[string]any) ToolResult {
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
	session := newSession(nil)
	session.Add("go")
	ctx, task, _ := session.Next()
	call := func(string, map[string]any) ToolResult {
		session.Say("the blue one")
		return ToolResult{Text: "no", IsError: true}
	}
	agent, requests := fakeModel(t, 20, call, reply{200, toolCallReply}, reply{200, doneReply})
	agent.session = session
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
