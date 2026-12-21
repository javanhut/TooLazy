//go:build darwin

package session

import (
	"context"
	"reflect"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

func TestSessionQueue(t *testing.T) {
	var status mac.Status
	session := New(func(now mac.Status) { status = now })
	session.Add("one")
	session.Say("two") // nothing is running, so it's a task
	session.Add("  ")
	if got := session.Waiting(); !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Fatalf("waiting: %q", got)
	}
	ctx, task, _ := session.Next()
	if task != "one" || status.Task != "one" || len(status.Queue) != 1 || status.State != string(Thinking) {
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

// With one task on the command line, the program ends after it, but not while the
// person can still say what's next.
func TestMicrophoneKeepsSessionOpen(t *testing.T) {
	session := New(nil)
	session.SetMicrophone(true)
	session.Add("one")
	session.Close()
	session.Next()
	session.Done()
	next := make(chan string)
	go func() {
		for {
			_, task, ok := session.Next()
			if !ok {
				close(next)
				return
			}
			next <- task
			session.Done()
		}
	}()
	select {
	case <-next:
		t.Fatal("ended although the microphone is on")
	case <-time.After(50 * time.Millisecond):
	}
	session.Say("two")
	if task := <-next; task != "two" {
		t.Errorf("started %q", task)
	}
	session.SetMicrophone(false)
	if _, more := <-next; more {
		t.Error("made up a task")
	}
}

func TestSessionPauseHoldsWork(t *testing.T) {
	session := New(nil)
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
