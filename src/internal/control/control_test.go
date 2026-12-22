package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type fakeOwner struct {
	mu       sync.Mutex
	settings Settings
	did      string
	key      string
}

func (f *fakeOwner) State() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return State{PID: 1, Mode: Run, Settings: f.settings}
}

func (f *fakeOwner) Set(change json.RawMessage) (err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings, err = Merge(f.settings, change)
	return err
}

func (f *fakeOwner) Do(action string) error { f.did = action; return errors.New("no " + action) }

func (f *fakeOwner) Models(_ context.Context, server Server) ([]string, error) {
	return []string{server.BaseURL}, nil
}

func (f *fakeOwner) SaveToken(base, value string) error { f.key = value; return nil }
func (f *fakeOwner) Remote(change RemoteChange) (string, error) {
	if change.Do != "pair" {
		return "", errors.New("no " + change.Do)
	}
	return "toolazy://pair", nil
}
func (f *fakeOwner) SaveKey(_ context.Context, key string) error { f.key = key; return nil }

// ask sends a line and returns what comes back, or "" if that's nothing.
func ask(t *testing.T, path, line string) (response Response, raw string) {
	t.Helper()
	connection, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	io.WriteString(connection, line+"\n")
	raw, _ = bufio.NewReader(connection).ReadString('\n')
	json.Unmarshal([]byte(raw), &response)
	return response, raw
}

func TestRequests(t *testing.T) {
	folder, err := os.MkdirTemp("", "tl") // short, because a socket's path has to be
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	os.Chmod(folder, 0o755)
	left := filepath.Join(folder, "99999999.sock") // no process has this number
	os.WriteFile(left, nil, 0o600)
	owner := &fakeOwner{settings: Settings{Model: "a", MaxTurns: 5}}
	stop, err := Listen(folder, owner)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(folder); info.Mode().Perm() != 0o700 {
		t.Errorf("others can get in: %v", info.Mode())
	}
	if _, err := os.Stat(left); err == nil {
		t.Error("left a dead socket")
	}
	path := filepath.Join(folder, strconv.Itoa(os.Getpid())+".sock")

	if got, _ := ask(t, path, `{}`); got.State.Settings.Model != "a" || got.Error != "" {
		t.Errorf("state: %+v", got)
	}
	if got, _ := ask(t, path, `{"set":{"model":"b"}}`); got.State.Settings.Model != "b" || got.State.Settings.MaxTurns != 5 {
		t.Errorf("set: %+v", got)
	}
	if got, _ := ask(t, path, `{"do":"stop"}`); got.Error != "no stop" || got.State.PID != 1 || owner.did != "stop" {
		t.Errorf("do: %+v", got)
	}
	if got, _ := ask(t, path, `{"models":{"base_url":"here"}}`); !reflect.DeepEqual(got.Models, []string{"here"}) {
		t.Errorf("models: %+v", got)
	}
	for _, key := range []string{"sk-secret", ""} {
		if got, raw := ask(t, path, `{"token":{"base_url":"https://example.org","value":"`+key+`"}}`); got.Error != "" || owner.key != key || strings.Contains(raw, "sk-secret") {
			t.Error("token change failed or exposed the token")
		}
		if got, raw := ask(t, path, `{"key":"`+key+`"}`); got.Error != "" || owner.key != key || strings.Contains(raw, "sk-secret") {
			t.Errorf("key %q: %s", key, raw)
		}
	}
	if got, err := Ask(path, Request{Remote: &RemoteChange{Do: "pair"}}, patience); err != nil || got.Link != "toolazy://pair" {
		t.Errorf("pair: %+v, %v", got, err)
	}
	if _, err := Ask(path, Request{Remote: &RemoteChange{Do: "on"}}, patience); err == nil || err.Error() != "no on" {
		t.Errorf("on: %v", err)
	}
	if got, _ := ask(t, path, `nonsense`); got.Error == "" {
		t.Error("nonsense was fine")
	}
	if _, raw := ask(t, path, `{"do":"`+strings.Repeat("x", requestMax)); raw != "" {
		t.Errorf("answered a request without an end: %s", raw)
	}
	stop()
	if _, err := os.Stat(path); err == nil {
		t.Error("the socket is still there")
	}
}

func TestMergeLeavesTheOriginalAlone(t *testing.T) {
	before := Settings{Apps: []string{"Notes", "Mail"}, MaxTurns: 3}
	after, err := Merge(before, json.RawMessage(`{"apps":["Safari"]}`))
	if err != nil || !reflect.DeepEqual(after.Apps, []string{"Safari"}) || before.Apps[0] != "Notes" || after.MaxTurns != 3 {
		t.Errorf("got %+v from %+v, %v", after, before, err)
	}
	if _, err := Merge(before, json.RawMessage(`{"api_key":"x"}`)); err == nil {
		t.Error("accepted an unknown setting")
	}
}
