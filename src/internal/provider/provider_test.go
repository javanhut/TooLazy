package provider

import (
	"context"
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
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "token")
	chat, err := New(Claude, ClaudeURL, ClaudeModel, "", &requests)
	if err != nil || chat.(*claudeChat).server.header.Get("Authorization") != "Bearer token" {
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
