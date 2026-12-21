//go:build darwin

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"toolazy/src/internal/control"
	"toolazy/src/internal/provider"
)

func TestServerTokens(t *testing.T) {
	t.Setenv("TOOLAZY_API_KEY", "")
	l := startLive(t, control.Run, "gemma")
	store := map[string]*fakeKeychain{}
	l.tokens = func(address string) tokenItem {
		if store[address] == nil {
			store[address] = &fakeKeychain{}
		}
		return store[address]
	}
	before, _ := l.take()
	for _, base := range []string{provider.OpenAIURL, before.baseURL} {
		for _, value := range []string{"dummy-secret", "replacement-secret", ""} {
			if err := l.SaveToken(base, value); err != nil {
				t.Fatal(err)
			}
			now, changed := l.take()
			if changed != (base == before.baseURL) || changed != (now.chat != before.chat) {
				t.Error("unexpected conversation change")
			}
			state := l.State()
			source := state.ServerToken
			if base == provider.OpenAIURL {
				source = state.OpenAIToken
			}
			if (source == control.SavedKey) != (value != "") {
				t.Errorf("unexpected status %s", source)
			}
			raw, _ := json.Marshal(state)
			if strings.Contains(string(raw), "-secret") {
				t.Error("token in state")
			}
			before = now
		}
	}
	if l.SaveToken(provider.OpenAIURL, "bad\nvalue") == nil {
		t.Error("saved invalid token")
	}
	t.Setenv("TOOLAZY_API_KEY", "environment")
	if l.SaveToken(provider.OpenAIURL, "hidden") == nil || l.State().OpenAIToken != control.EnvironmentKey {
		t.Error("environment conflict")
	}
}
