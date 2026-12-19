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
