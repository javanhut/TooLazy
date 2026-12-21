//go:build darwin

package main

import (
	"context"
	"sync"

	"toolazy/src/internal/control"
	"toolazy/src/internal/provider"
)

// claudeKey is the key for Claude that the person saved.
type claudeKey struct {
	keychain interface {
		Exists() bool
		Read() (string, error)
		Save(value string) error
	}
	// check says what's wrong with a new key.
	check func(ctx context.Context, key string) error

	mu sync.Mutex
	// known is the key once it was read, because macOS may ask the person each time.
	known string
}

func (k *claudeKey) read() (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.known != "" {
		return k.known, nil
	}
	var err error
	k.known, err = k.keychain.Read()
	return k.known, err
}

func (k *claudeKey) save(key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.keychain.Save(key); err != nil {
		return err
	}
	k.known = key
	return nil
}

func (k *claudeKey) source() control.KeySource {
	switch {
	case provider.KeyInEnvironment():
		return control.EnvironmentKey
	case k.keychain.Exists():
		return control.SavedKey
	}
	return control.NoKey
}
