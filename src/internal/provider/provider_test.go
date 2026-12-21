package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	"toolazy/src/internal/provider/providertest"
)

func TestIsLoopback(t *testing.T) {
	if isLoopback("http://localhost.example.com") || !isLoopback("http://[::1]:1/v1") {
		t.Error("takes another host for this Mac, or the other way around")
	}
}

func TestClaudeSignIn(t *testing.T) {
	for _, name := range []string{"TOOLAZY_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
		t.Setenv(name, "")
	}
	requests := 0
	if _, err := New(Claude, ClaudeURL, ClaudeModel, "", &requests); err == nil || !strings.Contains(err.Error(), "ant auth login") {
		t.Errorf("without a sign-in: %v", err)
	}
	defer func(before func() (string, error)) { SavedKey = before }(SavedKey)
	SavedKey = func() (string, error) { return "", errors.New("locked") }
	if _, err := New(Claude, ClaudeURL, ClaudeModel, "", &requests); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("with a locked keychain: %v", err)
	}
	SavedKey = func() (string, error) { return "saved", nil }
	chat, err := New(Claude, ClaudeURL, ClaudeModel, "", &requests)
	if err != nil || chat.(*claudeChat).server.header.Get("X-Api-Key") != "saved" {
		t.Errorf("with a saved key: %v", err)
	}
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "token")
	chat, err = New(Claude, ClaudeURL, ClaudeModel, "", &requests)
	if err != nil || chat.(*claudeChat).server.header.Get("Authorization") != "Bearer token" || chat.(*claudeChat).server.header.Get("X-Api-Key") != "" {
		t.Errorf("with a token: %v", err)
	}
	request := chat.(*claudeChat).request()
	if request["fallbacks"] != "default" || request["temperature"] != nil || request["tool_choice"] != nil {
		t.Errorf("request: %v", request)
	}
	// A key for Anthropic must not go to any other server.
	server := providertest.Script(t, "text/event-stream", providertest.ClaudeText("Hi."))
	chat, _ = New(Claude, server.URL, "m", "", &requests)
	chat.Say("hello")
	if _, err := chat.Reply(context.Background(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	if server.Headers[0].Get("Authorization") != "" || server.Headers[0].Get("X-Api-Key") != "" || server.Requests[0]["fallbacks"] != nil {
		t.Errorf("sent %v", server.Headers[0])
	}
}

// TestThinkingIsNotHeard covers each way a server sends thinking. Only the answer
// may reach the person.
func TestThinkingIsNotHeard(t *testing.T) {
	delta := func(text string) string {
		return `{"choices":[{"delta":{"content":` + providertest.Quoted(text) + `}}]}`
	}
	for name, test := range map[string]struct{ kind, format, answer, want string }{
		"Claude": {Claude, "text/event-stream", providertest.Events(
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Hmm, let me see."}}`,
			`{"type":"content_block_stop","index":0}`) + providertest.ClaudeText("Hi."), "Hi.\n"},
		"a field of its own": {OpenAI, "text/event-stream",
			providertest.Events(`{"choices":[{"delta":{"reasoning":"Hmm."}}]}`, delta("Hi."), "[DONE]"), "Hi."},
		"in the text, in pieces": {OpenAI, "text/event-stream",
			providertest.Events(delta("<thi"), delta("nk>\nHmm.</th"), delta("ink>\n\nH"), delta("i. 1 <"), delta(" 2"), "[DONE]"), "Hi. 1 < 2"},
		"in the text, whole": {OpenAI, "application/json",
			`{"choices":[{"message":{"role":"assistant","content":"<think>Hmm.</think>Hi."}}]}`, "Hi."},
	} {
		t.Setenv("ANTHROPIC_API_KEY", "")
		server := providertest.Script(t, test.format, test.answer)
		chat, err := New(test.kind, server.URL, "m", "", new(int))
		if err != nil {
			t.Fatal(err)
		}
		chat.Say("hello")
		heard := ""
		reply, err := chat.Reply(context.Background(), func(text string) { heard += text })
		if err != nil || heard != test.want || strings.Contains(reply.Text, "Hmm") || !strings.HasPrefix(reply.Text, "Hi.") {
			t.Errorf("%s: heard %q, answered %q, %v", name, heard, reply.Text, err)
		}
	}
}

func TestOnGrid(t *testing.T) {
	for family, want := range map[string]bool{"qwen35": true, "qwen3vl": true, "qwen25vl": false, "gemma4": false, "": false} {
		if onGrid(family) != want {
			t.Errorf("%q: %v", family, !want)
		}
	}
}
