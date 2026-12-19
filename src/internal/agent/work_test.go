package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"toolazy/src/internal/session"
)

func TestWorkRunsTheQueueAndWritesMetrics(t *testing.T) {
	agent, _ := fakeModel(t, 20, screenshot, reply{200, doneReply}, reply{401, "bad key"}, reply{200, doneReply})
	session := session.New(nil)
	for _, task := range []string{"one", "two", "three"} {
		session.Add(task)
	}
	session.Close()
	path := filepath.Join(t.TempDir(), "metrics.jsonl")
	var said []string
	none := func(string) (string, bool, error) { return "", false, nil }
	if err := Work(agent, session, path, none, func(text string) { said = append(said, text) }); err != nil {
		t.Errorf("the last task worked, but got %v", err)
	}
	if len(said) != 1 || !strings.Contains(said[0], "401") { // the model speaks for itself
		t.Errorf("said %q", said)
	}
	data, err := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if err != nil || len(lines) != 3 || !strings.Contains(lines[1], `"outcome":"error"`) || strings.Contains(string(data), "two") {
		t.Errorf("metrics: %s, %v", data, err)
	}
}

func TestDictationDoesNotSpeakOverNextPhrase(t *testing.T) {
	s := session.New(nil)
	s.Add("type “Hello”")
	s.Add("open Notes")
	s.Close()
	var replies []string
	quick := func(task string) (string, bool, error) { return task, true, nil }
	err := Work(&Agent{}, s, "", quick, func(text string) { replies = append(replies, text) })
	if err != nil || len(replies) != 1 || replies[0] != "open Notes" {
		t.Fatalf("got %q, %v", replies, err)
	}
}
