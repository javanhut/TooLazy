//go:build darwin

package main

import (
	"os"
	"strings"

	"toolazy/src/internal/control"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/provider"
)

type tokenItem interface {
	Exists() bool
	Read() (string, error)
	Save(string) error
}

func serverToken(address string) tokenItem {
	return mac.Secret("API token for " + address)
}

func readToken(address string) (string, error) {
	return serverToken(address).Read()
}

func (l *live) tokenSource(base string) control.KeySource {
	if l.tokens == nil {
		return ""
	}
	if os.Getenv("TOOLAZY_API_KEY") != "" {
		return control.EnvironmentKey
	}
	if address := provider.TokenAddress(base); address != "" && l.tokens(address).Exists() {
		return control.SavedKey
	}
	return control.NoKey
}

// SaveToken never copies a credential into the settings snapshot. Replace the
// conversation between tasks only if it uses this exact endpoint.
func (l *live) SaveToken(base, value string) error {
	l.changing.Lock()
	defer l.changing.Unlock()
	address := provider.TokenAddress(base)
	if address == "" {
		return notice.Errorf("Use an HTTPS server address or local loopback URL without credentials, query or fragment.")
	}
	if l.tokens == nil || os.Getenv("TOOLAZY_API_KEY") != "" {
		return notice.Errorf("This instance cannot change saved API tokens. Check TOOLAZY_API_KEY.")
	}
	if strings.ContainsFunc(value, func(r rune) bool { return r < 33 || r > 126 }) {
		return notice.Errorf("Enter just the token without spaces.")
	}
	if err := l.tokens(address).Save(value); err != nil {
		return notice.Errorf("Could not update the token in Keychain: %v", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if ready := l.ready.command; ready.provider == provider.OpenAI && provider.TokenAddress(ready.baseURL) == address {
		l.ready.chat = provider.NewOpenAI(ready.baseURL, ready.model, value, ready.effort, l.requests)
		l.fresh = true
	}
	return nil
}
