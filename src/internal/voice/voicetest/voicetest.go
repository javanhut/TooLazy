// Package voicetest simulates the microphone and the loudspeaker.
package voicetest

import (
	"slices"
	"sync"
	"time"
)

// Ear hears what a test says.
type Ear struct {
	mu     sync.Mutex
	Text   string
	At     time.Time
	On     bool
	echoes bool
	Fails  error
}

func (e *Ear) Open() (bool, error) { e.On = e.Fails == nil; return e.echoes, e.Fails }

func (e *Ear) Close() { e.On = false }

func (e *Ear) Heard() (string, time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.Text, e.At
}

func (e *Ear) Next() { e.Hear("", time.Time{}) }

func (e *Ear) Level() float64 { return 0.5 }

func (e *Ear) Problem() error { return nil }

// Hear has the person say something, last heard at the given time.
func (e *Ear) Hear(text string, at time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Text, e.At = text, at
}

// Mouth says one thing until it's told to get on with it.
type Mouth struct {
	mu     sync.Mutex
	said   []string
	number int // being said, from 1
	reach  int // characters of it
	Hushed bool
}

func (m *Mouth) Say(text string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.said = append(m.said, text); m.number == 0 || m.number > len(m.said) {
		m.number = len(m.said)
	}
	return len(m.said)
}

func (m *Mouth) Hush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.number, m.Hushed = len(m.said)+1, true
}

func (m *Mouth) Saying() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.number > 0 && m.number <= len(m.said)
}

func (m *Mouth) Position() (int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.number, m.reach
}

// SpeakTo has it get this many characters into what it's saying.
func (m *Mouth) SpeakTo(characters int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reach = characters
}

// All is everything it was asked to say.
func (m *Mouth) All() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.said)
}
