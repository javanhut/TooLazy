//go:build darwin

package desktop

import (
	"os"
	"runtime"
	"testing"

	"toolazy/src/internal/fixture"
	"toolazy/src/internal/keyboard"
	"toolazy/src/internal/mac"
)

// AppKit and reading the layout only work on the thread the process started with.
func init() { runtime.LockOSThread() }

// TestMain runs on the process's main thread, which reading the layout needs.
func TestMain(m *testing.M) {
	if kind := os.Getenv(fixtureVariable); kind != "" {
		fixture.Run(kind, os.Getenv(fixtureDisplay) == "2") // never returns
	}
	if !liveTests() {
		keyboard.LoadLayout()
		os.Exit(m.Run())
	}
	mac.Prepare()
	keyboard.LoadLayout()
	go func() { os.Exit(m.Run()) }()
	mac.Run()
}
