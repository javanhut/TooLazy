package main

import (
	"strings"
	"sync"
	"time"
	"unicode"

	"toolazy/internal/mac"
)

// ear is the microphone and the loudspeaker.
type ear interface {
	// Heard is what was said since Next, and when that last grew.
	Heard() (text string, at time.Time)
	Next()
	Say(text string)
	Hush()
	Saying() bool
}

type macEar struct{}

func (macEar) Heard() (string, time.Time) { return mac.Heard() }
func (macEar) Next()                      { mac.NextUtterance() }
func (macEar) Say(text string)            { mac.Say(text) }
func (macEar) Hush()                      { mac.Hush() }
func (macEar) Saying() bool               { return mac.Saying() }

// Voice turns what the person says into tasks and commands, as they speak. They
// can always interrupt: talking over the AI silences it, and "stop" doesn't wait
// for the end of a sentence. It can't approve anything. That takes a click,
// because anyone, or any video, can say "allow".
type Voice struct {
	ear     ear
	session *Session
	// echoes is whether the microphone picks up our own voice.
	echoes bool

	mu     sync.Mutex
	spoken string // what we last said aloud
}

const (
	// pauseLength is the silence that ends what someone is saying.
	pauseLength = 900 * time.Millisecond
	// commandPause is the same for a command, which mustn't be late.
	commandPause = 250 * time.Millisecond
)

// startVoice listens until the program ends.
func startVoice(session *Session) (*Voice, error) {
	echoes, err := mac.StartListening()
	if err != nil {
		return nil, err
	}
	voice := &Voice{ear: macEar{}, session: session, echoes: echoes}
	session.update(func() { session.resting, session.activity = listening, listening })
	logf("Listening. Say what to do, or “stop”, “pause” or “resume”.")
	go func() {
		for checked := time.Now(); ; pause(50) {
			voice.listen(time.Now())
			if time.Since(checked) > time.Second {
				checked = time.Now()
				if err := mac.ListeningProblem(); err != nil {
					logf("Stopped listening: %v. You can still type.", err)
					voice.say("I can't hear you any more.")
					session.update(func() { session.resting = idle })
					return
				}
			}
		}
	}()
	return voice, nil
}

// say speaks a reply, without any code or long lists.
func (v *Voice) say(text string) {
	text = clipped(oneLine(strings.NewReplacer("`", "", "*", "", "#", "").Replace(text)), 400)
	v.mu.Lock()
	v.spoken = text
	v.mu.Unlock()
	v.ear.Say(text)
}

// listen acts on what has been heard by now.
func (v *Voice) listen(now time.Time) {
	text, at := v.ear.Heard()
	said := spokenWords(text)
	if len(said) == 0 {
		return
	}
	if v.ear.Saying() {
		v.mu.Lock()
		own := v.echoes || isEcho(said, spokenWords(v.spoken))
		v.mu.Unlock()
		command := spokenCommand(said)
		if own && command == "" {
			if now.Sub(at) >= pauseLength {
				v.ear.Next()
			}
			return
		}
		v.ear.Hush()
	}
	quiet := now.Sub(at)
	if command := spokenCommand(said); command != "" && quiet >= commandPause {
		v.ear.Next()
		logf("Heard: %s", text)
		switch command {
		case "stop":
			v.session.Stop()
		case "pause":
			v.session.Pause()
		case "resume":
			v.session.Resume()
		}
		return
	}
	if quiet >= pauseLength {
		v.ear.Next()
		logf("Heard: %s", text)
		v.session.Say(text)
	}
}

func spokenWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(symbol rune) bool {
		return !unicode.IsLetter(symbol) && !unicode.IsNumber(symbol) && !unicode.IsMark(symbol)
	})
}

var spokenCommands = map[string]string{
	"stop": "stop", "stop it": "stop", "stop now": "stop", "stop stop": "stop", "wait stop": "stop", "no stop": "stop",
	"cancel": "stop", "cancel that": "stop",
	"pause": "pause", "hold on": "pause", "wait": "pause",
	"resume": "resume", "continue": "resume", "go on": "resume", "carry on": "resume",
}

// spokenCommand is the command someone gave, or "". Only a whole utterance
// counts: "stop the music" is a task.
func spokenCommand(said []string) string {
	trimmed := said
	for len(trimmed) > 1 && trimmed[len(trimmed)-1] == "please" {
		trimmed = trimmed[:len(trimmed)-1]
	}
	return spokenCommands[strings.Join(trimmed, " ")]
}

// isEcho reports whether what was heard is our own voice: nearly all of its
// words are in what we're saying.
func isEcho(said, spoken []string) bool {
	ours := map[string]bool{}
	for _, word := range spoken {
		ours[word] = true
	}
	known := 0
	for _, word := range said {
		if ours[word] {
			known++
		}
	}
	return known*10 >= len(said)*8
}
