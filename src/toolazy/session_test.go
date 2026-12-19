package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

func TestSessionQueue(t *testing.T) {
	var status mac.Status
	session := newSession(func(now mac.Status) { status = now })
	session.Add("one")
	session.Say("two") // nothing is running, so it's a task
	session.Add("  ")
	if got := session.Waiting(); !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Fatalf("waiting: %q", got)
	}
	ctx, task, _ := session.Next()
	if task != "one" || status.Task != "one" || len(status.Queue) != 1 || status.State != string(thinking) {
		t.Errorf("started %q, showing %+v", task, status)
	}
	session.Say("in blue")
	if got := session.Notes(); !reflect.DeepEqual(got, []string{"in blue"}) || len(session.Notes()) != 0 {
		t.Errorf("notes: %q", got)
	}
	session.Say("too late")
	session.Done()
	if got := session.Waiting(); !reflect.DeepEqual(got, []string{"too late", "two"}) || ctx.Err() == nil {
		t.Errorf("waiting: %q", got)
	}

	ctx, _, _ = session.Next()
	session.Stop()
	if ctx.Err() == nil || session.Check() == nil || len(session.Waiting()) != 0 {
		t.Error("stopping didn't end the task and clear the queue")
	}
	session.Done()
	if err := session.Check(); err != nil {
		t.Errorf("the next task is stopped too: %v", err)
	}
	session.Close()
	if _, task, ok := session.Next(); ok {
		t.Errorf("made up a task: %q", task)
	}
}

func TestSessionPauseHoldsWork(t *testing.T) {
	session := newSession(nil)
	session.Pause()
	session.Add("one")
	started := make(chan string)
	go func() { _, task, _ := session.Next(); started <- task }()
	select {
	case task := <-started:
		t.Fatalf("started %q while paused", task)
	case <-time.After(50 * time.Millisecond):
	}
	session.Resume()
	if task := <-started; task != "one" {
		t.Errorf("started %q", task)
	}

	session.Pause()
	ctx, cancel := context.WithCancel(context.Background())
	waited := make(chan error)
	go func() { waited <- session.Wait(ctx) }()
	cancel()
	if err := <-waited; err == nil {
		t.Error("a stopped task went on after a pause")
	}
	go func() { waited <- session.Wait(context.Background()) }()
	session.Resume()
	if err := <-waited; err != nil {
		t.Error(err)
	}
}

func TestChatLines(t *testing.T) {
	session := newSession(nil)
	for _, line := range []string{"make a note", "then close it", "/pause"} {
		chatLine(session, line)
	}
	if got := chatLine(session, "/queue"); got != "1. make a note\n2. then close it" {
		t.Errorf("queue: %q", got)
	}
	if session.Check() == nil {
		t.Error("/pause did nothing")
	}
	chatLine(session, "/resume")
	if got := chatLine(session, "/nonsense"); got != chatHelp || len(session.Waiting()) != 2 {
		t.Errorf("an unknown command became a task: %q", session.Waiting())
	}
	chatLine(session, "/clear")
	if len(session.Waiting()) != 0 {
		t.Error("/clear did nothing")
	}
}

func TestWorkRunsTheQueueAndWritesMetrics(t *testing.T) {
	agent, _ := fakeModel(t, 20, screenshot, reply{200, doneReply}, reply{401, "bad key"}, reply{200, doneReply})
	session := newSession(nil)
	readTasks(session, strings.NewReader("one\ntwo\nthree"), true)
	path := filepath.Join(t.TempDir(), "metrics.jsonl")
	var said []string
	none := func(string) (string, bool, error) { return "", false, nil }
	if err := work(agent, session, path, none, func(text string) { said = append(said, text) }); err != nil {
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

// MARK: Voice

// fakeEar hears what a test says.
type fakeEar struct {
	mu     sync.Mutex
	heard  string
	at     time.Time
	open   bool
	echoes bool
	fails  error
}

func (e *fakeEar) Open() (bool, error) { e.open = e.fails == nil; return e.echoes, e.fails }
func (e *fakeEar) Close()              { e.open = false }
func (e *fakeEar) Heard() (string, time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.heard, e.at
}
func (e *fakeEar) Next()          { e.hear("", time.Time{}) }
func (e *fakeEar) Level() float64 { return 0.5 }
func (e *fakeEar) Problem() error { return nil }
func (e *fakeEar) hear(text string, at time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.heard, e.at = text, at
}

// fakeMouth says one thing until it's told to get on with it.
type fakeMouth struct {
	mu     sync.Mutex
	said   []string
	number int // being said, from 1
	reach  int // characters of it
	hushed bool
}

func (m *fakeMouth) Say(text string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.said = append(m.said, text); m.number == 0 || m.number > len(m.said) {
		m.number = len(m.said)
	}
	return len(m.said)
}
func (m *fakeMouth) Hush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.number, m.hushed = len(m.said)+1, true
}
func (m *fakeMouth) Saying() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.number > 0 && m.number <= len(m.said)
}
func (m *fakeMouth) Position() (int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.number, m.reach
}
func (m *fakeMouth) all() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.said)
}

func TestVoice(t *testing.T) {
	now := time.Now()
	for name, test := range map[string]struct {
		heard  string
		quiet  time.Duration
		saying string
		echoes bool

		queue  []string
		paused bool
		hushed bool
	}{
		"mid-sentence":        {heard: "open the", quiet: 400 * time.Millisecond},
		"a task":              {heard: "Open the calendar", quiet: time.Second, queue: []string{"Open the calendar"}},
		"a command at once":   {heard: "Pause, please.", quiet: 300 * time.Millisecond, paused: true},
		"not a command":       {heard: "pause the music", quiet: time.Second, queue: []string{"pause the music"}},
		"talking over it":     {heard: "no the other", quiet: 0, saying: "I opened the calendar", hushed: true},
		"its own voice":       {heard: "I opened the", quiet: time.Second, saying: "I opened the calendar."},
		"no echo cancelling":  {heard: "something misheard", quiet: time.Second, saying: "I opened it", echoes: true},
		"command through any": {heard: "pause", quiet: 300 * time.Millisecond, saying: "I opened it", echoes: true, paused: true, hushed: true},
	} {
		ear, mouth := &fakeEar{heard: test.heard, at: now.Add(-test.quiet)}, &fakeMouth{}
		session := newSession(nil)
		voice := &Voice{ear: ear, mouth: mouth, session: session, echoes: test.echoes, aloudAlways: true}
		if test.saying != "" {
			voice.say(test.saying)
		}
		voice.listen(now)
		if got := session.Waiting(); !reflect.DeepEqual(got, test.queue) && len(got)+len(test.queue) > 0 {
			t.Errorf("%s: queue %q", name, got)
		}
		if paused := session.Check() != nil; paused != test.paused || mouth.hushed != test.hushed {
			t.Errorf("%s: paused %v, hushed %v", name, paused, mouth.hushed)
		}
	}
}

func TestVoiceStopsATask(t *testing.T) {
	session := newSession(nil)
	session.Add("one")
	ctx, _, _ := session.Next()
	now := time.Now()
	voice := &Voice{ear: &fakeEar{heard: "Stop!", at: now.Add(-300 * time.Millisecond)}, mouth: &fakeMouth{}, session: session}
	voice.listen(now)
	if ctx.Err() == nil {
		t.Error("the task goes on")
	}
}
