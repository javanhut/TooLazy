//go:build darwin

package main

import (
	"archive/tar"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"toolazy/src/internal/version"
)

// published is a server with a TooLazy whose installer is this script.
func published(t *testing.T, number, script string) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		packed := gzip.NewWriter(w)
		files := tar.NewWriter(packed)
		for name, text := range map[string]string{"version.toml": `version = "` + number + "\"\n", "scripts/update.sh": script} {
			files.WriteHeader(&tar.Header{Name: "TooLazy-main/" + name, Mode: 0o600, Size: int64(len(text))})
			files.Write([]byte(text))
		}
		files.Close()
		packed.Close()
	}))
	t.Cleanup(server.Close)
	return server.URL
}

const obedient = `: >"$1/ready"; while [ ! -e "$1/go" ]; do kill -0 "$2" || exit 1; sleep 0.02; done; echo installed`

type updating struct {
	*updater
	busy  atomic.Bool
	left  atomic.Int32
	steps chan updateStep
}

func newUpdate(t *testing.T, number, script string) *updating {
	u := &updating{steps: make(chan updateStep, 10)}
	u.updater = &updater{folder: t.TempDir(), source: published(t, number, script), rest: 40 * time.Millisecond,
		resting: func() bool { return !u.busy.Load() },
		leave:   func(version.Version) error { u.left.Add(1); return nil },
		show:    func(step updateStep, _ version.Version) { u.steps <- step }}
	u.allowed.Store(true)
	return u
}

func (u *updating) next(t *testing.T, want updateStep) {
	t.Helper()
	select {
	case got := <-u.steps:
		if got != want {
			t.Fatalf("step %d, want %d", got, want)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("never came to step %d", want)
	}
}

func (u *updating) log() string {
	data, _ := os.ReadFile(filepath.Join(u.folder, updateLog))
	return string(data)
}

func eventually(t *testing.T, what string, true func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !true(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never: " + what)
		}
	}
}

// TestUpdateWaitsForRest builds at once, but doesn't replace a TooLazy that's working.
func TestUpdateWaitsForRest(t *testing.T) {
	u := newUpdate(t, "9.0.0", obedient)
	u.busy.Store(true)
	u.offer(version.Version{Major: 9})
	u.next(t, building)
	u.next(t, waitingToRest)
	time.Sleep(200 * time.Millisecond)
	if u.left.Load() != 0 || u.log() != "" {
		t.Fatal("replaced it during a task")
	}
	u.offer(version.Version{Major: 9}) // the next check says the same
	u.busy.Store(false)
	eventually(t, "installed", func() bool { return strings.Contains(u.log(), "installed") })
	if u.left.Load() != 1 {
		t.Errorf("left %d times", u.left.Load())
	}
}

func TestUpdateFails(t *testing.T) {
	for name, u := range map[string]*updating{
		"doesn't build":  newUpdate(t, "9.0.0", "echo broken; exit 1"),
		"older than due": newUpdate(t, "8.0.0", obedient),
	} {
		u.offer(version.Version{Major: 9})
		u.next(t, building)
		u.next(t, updateFailed)
		if u.left.Load() != 0 {
			t.Errorf("%s: left anyway", name)
		}
		u.offer(version.Version{Major: 9})
		select {
		case <-u.steps:
			t.Errorf("%s: goes on trying", name)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func TestUpdateTurnedOff(t *testing.T) {
	u := newUpdate(t, "9.0.0", obedient)
	u.allowed.Store(false)
	u.offer(version.Version{Major: 9})
	select {
	case <-u.steps:
		t.Fatal("updates though it's off")
	case <-time.After(50 * time.Millisecond):
	}
	u.allowed.Store(true)
	u.busy.Store(true)
	done := make(chan error, 1)
	go func() { done <- u.install(version.Version{Major: 9}) }()
	u.next(t, building)
	u.next(t, waitingToRest)
	u.allowed.Store(false)
	if err := <-done; err != nil || u.left.Load() != 0 || u.log() != "" {
		t.Errorf("%v, left %d times, %q", err, u.left.Load(), u.log())
	}
}

// TestGoOn has the same model and microphone after an update, once.
func TestGoOn(t *testing.T) {
	folder := t.TempDir()
	opened, _ := parseCommand(whenOpened)
	if _, on := goOn(folder, opened); on {
		t.Error("goes on from nothing")
	}
	settings := settingsOf(opened)
	settings.Model, settings.Microphone, settings.MaxTurns = "gemma", false, 9
	if err := keepForRestart(folder, settings); err != nil {
		t.Fatal(err)
	}
	if got, on := goOn(folder, opened); !on || got.model != "gemma" || got.voice || got.maxTurns != 9 {
		t.Errorf("%v, %+v", on, got)
	}
	if _, on := goOn(folder, opened); on {
		t.Error("goes on twice")
	}
	keepForRestart(folder, settings)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(folder, restartFile), old, old)
	if _, on := goOn(folder, opened); on {
		t.Error("goes on from long ago")
	}
}

func TestUpdatedSaysSoOnce(t *testing.T) {
	folder := t.TempDir()
	one, two := version.Version{Minor: 1}, version.Version{Minor: 2}
	for _, step := range []struct {
		current version.Version
		want    bool
	}{{one, false}, {one, false}, {two, true}, {two, false}, {one, false}} {
		if got := updated(folder, step.current); got != step.want {
			t.Errorf("%s: %v", step.current, got)
		}
	}
	folder = t.TempDir()
	os.WriteFile(filepath.Join(folder, "updates.json"), []byte("{}"), 0o600) // from before this was kept
	if !updated(folder, two) || updated(folder, two) {
		t.Error("an update from an older TooLazy isn't mentioned once")
	}
}
