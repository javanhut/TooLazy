//go:build darwin

package agent

import (
	"context"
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

func TestGoalAfterShortcutReachesPlannerIntact(t *testing.T) {
	const goal = "How many hours are in three days? Show me in the app for arithmetic."
	a, requests := fakeModel(t, 3, screenshot, reply{200, toolCallReply}, reply{200, doneReply})
	s := session.New(nil)
	s.Add("new tab")
	s.Add(goal)
	s.Close()
	quick := func(task string) (string, bool, error) { return "", task == "new tab", nil }
	if err := Work(a, s, "", quick, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if len(*requests) != 2 || a.Last.ToolCalls != 1 {
		t.Fatalf("expected inspection and follow-up, got %v", a.Last)
	}
	msgs := (*requests)[0]["messages"].([]any)
	if msgs[len(msgs)-1].(map[string]any)["content"] != goal {
		t.Fatal("planner did not receive the original goal")
	}
}

// TestSwitchStartsAfresh checks that another model gets the next task, and nothing
// of the conversation before it.
func TestSwitchStartsAfresh(t *testing.T) {
	a, before := fakeModel(t, 3, screenshot, reply{200, doneReply})
	b, after := fakeModel(t, 3, screenshot, reply{200, doneReply})
	s := session.New(nil)
	s.Add("one")
	s.Add("two")
	s.Close()
	quick := func(task string) (string, bool, error) {
		if task == "two" {
			a.Switch(b.chat, "other")
		}
		return "", false, nil
	}
	if err := Work(a, s, "", quick, func(string) {}); err != nil || a.Last.Model != "other" {
		t.Fatalf("got %v, %+v", err, a.Last)
	}
	if len(*before) != 1 || len(*after) != 1 {
		t.Fatalf("the first got %d requests, the second %d", len(*before), len(*after))
	}
	messages := (*after)[0]["messages"].([]any)
	if len(messages) != 2 || messages[1].(map[string]any)["content"] != "two" { // after the system prompt
		t.Errorf("the second got %v", messages[1:])
	}
}

// TestLimitAndThink checks settings that change between tasks, in one conversation.
func TestLimitAndThink(t *testing.T) {
	a, requests := fakeModel(t, 3, screenshot, reply{200, doneReply}, reply{200, toolCallReply})
	if _, err := a.Run(context.Background(), "one"); err != nil {
		t.Fatal(err)
	}
	a.chat.Think("high")
	a.Limit(1)
	if _, err := a.Run(context.Background(), "two"); err == nil || a.Last.Outcome != "turn limit" {
		t.Errorf("got %v, %+v", err, a.Last)
	}
	if first, second := (*requests)[0], (*requests)[1]; first["reasoning_effort"] == "high" || second["reasoning_effort"] != "high" ||
		len(second["messages"].([]any)) <= len(first["messages"].([]any)) {
		t.Errorf("got %v, then %v", first, second)
	}
}
