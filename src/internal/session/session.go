//go:build darwin

// Package session is how the person steers the AI: tasks, pausing and stopping.
package session

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
)

// Activity is what the AI is doing, as the menu bar shows it.
type Activity string

const (
	Idle      Activity = "Idle"
	Thinking  Activity = "Thinking"
	Acting    Activity = "Using your Mac"
	Asking    Activity = "Waiting for your approval"
	Listening Activity = "Listening"
	// Handing is waiting for the person to do something only they may do, such as
	// a CAPTCHA.
	Handing Activity = "Waiting for you"
)

// order is a task that waits its turn. away is whether it came from a paired phone,
// so that the person may not be at the Mac to see what it does.
type order struct {
	text string
	away bool
}

// Session is what the person controls from outside the AI's work: pausing,
// stopping, and what to do next. Anything may call it at any time.
type Session struct {
	// Local handles what must not wait for the current task or reach a model, such
	// as turning off the camera, and reports whether it did. Set it before use. It
	// may be nil, and must not block.
	Local func(text string) bool

	mu       sync.Mutex
	activity Activity
	// resting is the activity to show when there's no work.
	resting Activity
	paused  bool
	task    string
	// away is whether the current task was given from a paired phone.
	away    bool
	queue   []order
	notes   []string // said while a task runs, for the model to take into account
	cancel  context.CancelFunc
	stopped bool // the current task was stopped
	closed  bool // no more tasks will be added
	// microphone is whether the person can speak up at any time, so more may come
	// even if closed.
	microphone bool
	// cut ends what the model is saying, because the person spoke. It's nil while
	// there's nothing to cut short.
	cut func()

	// changed is closed and replaced whenever anything above changes.
	changed chan struct{}
	publish func(mac.Status)
}

// New makes a session that reports every change to publish, which may be nil.
func New(publish func(mac.Status)) *Session {
	return &Session{activity: Idle, resting: Idle, changed: make(chan struct{}), publish: publish}
}

// update changes the session and tells everyone who waits for it or shows it.
func (s *Session) update(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
	s.announce()
}

// announce says that something changed. The caller holds the lock.
func (s *Session) announce() {
	close(s.changed)
	s.changed = make(chan struct{})
	if s.publish != nil {
		s.publish(s.status())
	}
}

func (s *Session) status() mac.Status {
	status := mac.Status{Symbol: "◇", State: string(s.activity), Task: phrase.Clipped(phrase.OneLine(s.task), 60), Paused: s.paused}
	if s.activity != Idle {
		status.Symbol = "◆"
	}
	if s.paused {
		status.Symbol, status.State = "❚❚", "Paused"
	}
	for _, waiting := range s.queue {
		status.Queue = append(status.Queue, phrase.Clipped(phrase.OneLine(waiting.text), 60))
	}
	return status
}

// Doing shows what the AI is doing now, and returns what it was doing before.
func (s *Session) Doing(now Activity) (before Activity) {
	s.update(func() { before, s.activity = s.activity, now })
	return before
}

func (s *Session) Pause() { s.update(func() { s.paused = true }) }

func (s *Session) Resume() { s.update(func() { s.paused = false }) }

// Stop ends the current task and forgets the ones waiting.
func (s *Session) Stop() {
	s.update(func() {
		s.queue, s.notes, s.paused = nil, nil, false
		if s.cancel != nil {
			s.stopped = true
			s.cancel()
		}
	})
}

// Add puts a task at the end of the queue.
func (s *Session) Add(task string) {
	if s.Local != nil && s.Local(task) {
		return
	}
	if task = strings.TrimSpace(task); task != "" {
		s.update(func() { s.queue = append(s.queue, order{text: task}) })
	}
}

// SayAway is Say for a paired phone. It only steers a task that came from a phone too,
// because one given at the Mac may run with fewer questions. Local commands, such as
// turning on the camera, aren't for someone who isn't there.
func (s *Session) SayAway(text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	s.update(func() {
		if s.cancel == nil || !s.away {
			s.queue = append(s.queue, order{text, true})
			return
		}
		s.notes = append(s.notes, text)
		if s.cut != nil {
			s.cut()
		}
	})
}

// Away is whether the current task was given from a paired phone.
func (s *Session) Away() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.away
}

// StopAway ends the current task if it came from a phone, and forgets the ones waiting
// that did. Tasks given at the Mac go on.
func (s *Session) StopAway() {
	s.update(func() {
		s.queue = slices.DeleteFunc(s.queue, func(waiting order) bool { return waiting.away })
		if s.away && s.cancel != nil {
			s.notes, s.stopped = nil, true
			s.cancel()
		}
	})
}

// Say passes something on to the task being worked on, or makes it a task if
// there is none.
func (s *Session) Say(text string) {
	if s.Local != nil && s.Local(text) {
		return
	}
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	s.update(func() {
		if s.cancel != nil {
			s.notes = append(s.notes, text)
			if s.cut != nil {
				s.cut()
			}
		} else {
			s.queue = append(s.queue, order{text: text})
		}
	})
}

// Interruptible has cut called as soon as the person says something, or at once if
// they already have. The result ends that.
func (s *Session) Interruptible(cut func()) (end func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.notes) > 0 {
		cut()
	}
	s.cut = cut
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cut = nil
	}
}

// Spoken is whether the person has said something the model doesn't know yet.
func (s *Session) Spoken() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.notes) > 0
}

// SetMicrophone says whether the person is being listened to.
func (s *Session) SetMicrophone(on bool) {
	s.update(func() {
		s.microphone, s.resting = on, Idle
		if on {
			s.resting = Listening
		}
		if s.cancel == nil {
			s.activity = s.resting
		}
	})
}

// Begin allows work again after Abort. They are for work that isn't a task of
// ours, such as a call from another app.
func (s *Session) Begin() { s.update(func() { s.stopped = false }) }

func (s *Session) Abort() { s.update(func() { s.stopped = true }) }

// Now is what's going on.
func (s *Session) Now() (doing Activity, working, paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activity, s.cancel != nil, s.paused
}

// Clear forgets the waiting tasks, and returns how many there were.
func (s *Session) Clear() (count int) {
	s.update(func() { count, s.queue = len(s.queue), nil })
	return count
}

// Close says that no more tasks will come, so Next may end.
func (s *Session) Close() { s.update(func() { s.closed = true }) }

// Waiting lists the tasks that haven't started.
func (s *Session) Waiting() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var tasks []string
	for _, waiting := range s.queue {
		tasks = append(tasks, waiting.text)
	}
	return tasks
}

// Notes takes what was said since the last call.
func (s *Session) Notes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	notes := s.notes
	s.notes = nil
	return notes
}

// Next waits for a task and starts it. The context ends when the person stops the
// task. False means there are none left and none will come.
func (s *Session) Next() (context.Context, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.paused || len(s.queue) == 0 {
		if s.closed && !s.microphone && len(s.queue) == 0 {
			return nil, "", false
		}
		changed := s.changed
		s.mu.Unlock()
		<-changed
		s.mu.Lock()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.task, s.away, s.queue = s.queue[0].text, s.queue[0].away, s.queue[1:]
	s.cancel, s.stopped, s.activity = cancel, false, Thinking
	s.announce()
	return ctx, s.task, true
}

// Done ends the current task. What was said too late for it becomes the next one.
func (s *Session) Done() {
	s.update(func() {
		if s.cancel != nil {
			s.cancel()
		}
		// What was said during a phone's task stays as careful as that one, whoever said it.
		var late []order
		for _, note := range s.notes {
			late = append(late, order{note, s.away})
		}
		s.queue = append(late, s.queue...)
		s.task, s.away, s.cancel, s.stopped, s.activity, s.notes = "", false, nil, false, s.resting, nil
	})
}

// Wait returns once the person isn't pausing the AI. It gives up when ctx ends.
func (s *Session) Wait(ctx context.Context) error {
	for {
		s.mu.Lock()
		paused, changed := s.paused, s.changed
		s.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if !paused {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
		}
	}
}

// Check fails while the person has paused or stopped the AI.
func (s *Session) Check() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.stopped:
		return notice.Errorf("The user stopped this task. Do not continue unless they ask you to.")
	case s.paused:
		return notice.Errorf("The user paused you. Do nothing until they resume; then look at the screen again.")
	}
	return nil
}

// Obey carries out what the person picks in the menu bar or on the widget, for as
// long as the program runs. stop is called along with stopping the task,
// microphone to turn listening on or off, model to choose another model, camera
// to turn it on or off, and version with either command about new versions.
func (s *Session) Obey(stop, microphone, model func(), camera func(on bool), version func(mac.Command)) {
	for {
		command, text := mac.NextCommand()
		switch command {
		case mac.PauseCommand:
			s.Pause()
		case mac.ResumeChosen:
			s.Resume()
		case mac.StopCommand:
			s.Stop()
			stop()
		case mac.MicrophoneCommand:
			go microphone() // it may have to wait for the person's permission
		case mac.ModelCommand:
			go model() // it waits for the person to choose
		case mac.CameraOnCommand, mac.CameraOffCommand:
			camera(command == mac.CameraOnCommand)
		case mac.NewsCommand, mac.CheckingCommand:
			version(command)
		case mac.SayCommand:
			s.Say(text)
		case mac.AddCommand:
			s.Add(text)
		case mac.ClearCommand:
			s.Clear()
		default:
			time.Sleep(50 * time.Millisecond)
		}
	}
}
