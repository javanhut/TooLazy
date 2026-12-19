package main

import (
	"strings"
	"sync"
	"time"
	"unicode"

	"toolazy/src/internal/mac"
)

// ear turns what the microphone picks up into text.
type ear interface {
	// Open starts the microphone, asking macOS for permission if needed. echoes
	// means it may hear our own voice too. Close turns the microphone off.
	Open() (echoes bool, err error)
	Close()
	// Heard is what was said since Next, and when the person was last heard.
	Heard() (text string, at time.Time)
	Next()
	// Level is how loud it is now, from 0 to 1.
	Level() float64
	// Problem says why it stopped working, or nil.
	Problem() error
}

// mouth speaks aloud, one thing after another.
type mouth interface {
	// Say queues something to speak and returns its number, counted from 1.
	Say(text string) int
	// Hush stops speaking and forgets what's queued.
	Hush()
	Saying() bool
	// Position is what is being spoken, or was last, and how many of its
	// characters have been.
	Position() (number, characters int)
}

// macEar recognizes speech with macOS, only ever on this Mac.
type macEar struct{}

func (macEar) Open() (bool, error)        { return mac.StartListening() }
func (macEar) Close()                     { mac.StopListening() }
func (macEar) Heard() (string, time.Time) { return mac.Heard() }
func (macEar) Next()                      { mac.NextUtterance() }
func (macEar) Level() float64             { return mac.VoiceLevel() }
func (macEar) Problem() error             { return mac.ListeningProblem() }

// macMouth speaks with the voice chosen in System Settings.
type macMouth struct{}

func (macMouth) Say(text string) int  { return mac.Say(text) }
func (macMouth) Hush()                { mac.Hush() }
func (macMouth) Saying() bool         { return mac.Saying() }
func (macMouth) Position() (int, int) { return mac.SpeechPosition() }

// Voice turns what the person says into tasks and commands, as they speak, and
// speaks the model's replies while they arrive. The person can always interrupt:
// talking over the AI silences it, and "stop" doesn't wait for the end of a
// sentence. It can't approve anything. That takes a click, because anyone, or any
// video, can say "allow".
type Voice struct {
	ear     ear
	mouth   mouth
	session *Session
	// aloudAlways is whether replies are spoken even while the microphone is off.
	// Otherwise they're only shown then.
	aloudAlways bool
	// switching is held while the microphone is being turned on or off.
	switching sync.Mutex

	mu    sync.Mutex
	on    bool // the microphone is on
	round int  // counts how often it was turned on
	// echoes is whether the microphone picks up our own voice.
	echoes    bool
	dictating bool // what's said is typed, not carried out
	dictated  bool // something already was

	// What is being spoken. Sentences are numbered by the mouth.
	sentences []sentence
	earlier   []sentence // of replies before, which may still be playing
	splitter  splitter
	muted     bool   // the person spoke over the current reply
	reached   string // how far it had got by then
	length    int    // characters queued of this reply

	// caption shows what was heard or is being said. It may be nil.
	caption func(text string)
}

type sentence struct {
	number int
	text   string
}

const (
	// pauseLength is the silence that ends what someone is saying.
	pauseLength = 900 * time.Millisecond
	// sentencePause is the same after what sounds like a whole sentence, and
	// thinkingPause after a word that has to be followed by something.
	sentencePause = 550 * time.Millisecond
	thinkingPause = 1600 * time.Millisecond
	// commandPause is the same for a command, which mustn't be late.
	commandPause = 250 * time.Millisecond

	// speechLimit is how much of a reply is spoken. Nobody wants a page read out.
	speechLimit = 600
)

// SetListening turns the microphone on or off. While it's on, the person is heard
// all the time, also while the AI works.
func (v *Voice) SetListening(on bool) error {
	if !v.switching.TryLock() {
		return nil // pressed twice; the first is still waiting for macOS
	}
	defer v.switching.Unlock()
	v.mu.Lock()
	already := v.on == on
	v.mu.Unlock()
	if already {
		return nil
	}
	if !on {
		v.ear.Close()
		v.mu.Lock()
		v.on, v.dictating = false, false
		v.mu.Unlock()
		v.session.SetMicrophone(false)
		logf("The microphone is off.")
		return nil
	}
	echoes, err := v.ear.Open()
	if err != nil {
		return err
	}
	v.mu.Lock()
	v.on, v.echoes = true, echoes
	v.round++
	round := v.round
	v.mu.Unlock()
	v.session.SetMicrophone(true)
	logf("Listening. Say what to do, or “stop”, “pause”, “resume” or “stop listening”.")
	go v.run(round)
	return nil
}

// Listening is whether the microphone is on.
func (v *Voice) Listening() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.on
}

// run acts on what is heard until the microphone is turned off.
func (v *Voice) run(round int) {
	current := func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return v.on && v.round == round
	}
	for checked := time.Now(); current(); pause(30) {
		v.listen(time.Now())
		if time.Since(checked) > time.Second {
			checked = time.Now()
			if err := v.ear.Problem(); err != nil {
				logf("Stopped listening: %v. You can still type.", err)
				v.SetListening(false)
				v.say("I can't hear you any more. You can still type.")
				return
			}
		}
	}
}

// MARK: Speaking

// say speaks something that isn't part of a model's reply.
func (v *Voice) say(text string) {
	v.Begin()
	v.Hear(text)
	v.End()
}

// Begin starts a new reply. The end of the one before may still be playing.
func (v *Voice) Begin() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.earlier = append(v.earlier, v.sentences...)
	v.earlier = v.earlier[max(0, len(v.earlier)-20):]
	v.sentences, v.splitter, v.muted, v.reached, v.length = nil, splitter{}, false, "", 0
}

// Hear takes the next piece of a reply. Each sentence is spoken once it's complete.
func (v *Voice) Hear(text string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, sentence := range v.splitter.add(text) {
		v.speak(sentence)
	}
}

// End speaks what's left of a reply.
func (v *Voice) End() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if rest := v.splitter.rest(); rest != "" {
		v.speak(rest)
	}
}

// speak queues one sentence. The caller holds the lock.
func (v *Voice) speak(text string) {
	text = oneLine(strings.NewReplacer("`", "", "*", "", "#", "").Replace(text))
	if v.muted || text == "" {
		return
	}
	if v.caption != nil {
		v.caption(text)
	}
	if !v.on && !v.aloudAlways {
		v.sentences = append(v.sentences, sentence{0, text}) // shown is as good as said
		return
	}
	if v.length > speechLimit {
		return
	}
	if v.length += len([]rune(text)); v.length > speechLimit {
		text = clipped(text, 200) + " There's more, in writing."
	}
	v.sentences = append(v.sentences, sentence{v.mouth.Say(text), text})
}

// Reached is how much of this reply was really spoken.
func (v *Voice) Reached() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.muted {
		return v.reached
	}
	return v.spokenSoFar()
}

func (v *Voice) spokenSoFar() string {
	number, characters := v.mouth.Position()
	var said []string
	for _, sentence := range v.sentences {
		switch {
		case sentence.number < number:
			said = append(said, sentence.text)
		case sentence.number == number && characters > 0:
			runes := []rune(sentence.text)
			said = append(said, string(runes[:min(characters, len(runes))]))
		}
	}
	return strings.Join(said, " ")
}

// Hush silences the AI for the rest of this reply.
func (v *Voice) Hush() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.muted {
		v.reached, v.muted = v.spokenSoFar(), true
	}
	v.mouth.Hush()
}

// aloud is the words of everything that may be coming out of the loudspeaker.
func (v *Voice) aloud() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var words []string
	for _, sentence := range append(v.earlier[:len(v.earlier):len(v.earlier)], v.sentences...) {
		words = append(words, spokenWords(sentence.text)...)
	}
	return words
}

// MARK: Listening

// listen acts on what has been heard by now.
func (v *Voice) listen(now time.Time) {
	text, at := v.ear.Heard()
	said := spokenWords(text)
	if len(said) == 0 {
		return
	}
	quiet := now.Sub(at)
	command := spokenCommand(said)
	if v.mouth.Saying() {
		v.mu.Lock()
		echoes := v.echoes
		v.mu.Unlock()
		if command == "" && (echoes || isEcho(said, v.aloud())) {
			if quiet >= pauseLength {
				v.ear.Next()
			}
			return
		}
		v.Hush()
	}
	if v.caption != nil {
		v.caption("“" + text + "”")
	}
	if command != "" && quiet >= commandPause {
		v.ear.Next()
		logf("Heard: %s", text)
		v.obey(command)
		return
	}
	if quiet < patience(text, said) {
		return
	}
	v.ear.Next()
	logf("Heard: %s", text)
	v.session.Say(v.dictation(text))
}

// dictation turns what was said into an order to type it, if that's what the
// person wants. It goes through the same checks as any other typing.
func (v *Voice) dictation(text string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.dictating || v.session.Working() {
		return text
	}
	if v.dictated {
		text = " " + text
	}
	v.dictated = true
	return typeOrder + text + "”"
}

// Finish waits until everything has been said.
func (v *Voice) Finish() {
	for deadline := time.Now().Add(time.Minute); v.mouth.Saying() && time.Now().Before(deadline); {
		pause(50)
	}
}

func (v *Voice) obey(command string) {
	switch command {
	case "stop":
		v.session.Stop()
	case "pause":
		v.session.Pause()
	case "resume":
		v.session.Resume()
	case "quiet": // it's silent by now
	case "mute":
		v.SetListening(false)
	case "dictate", "dictated":
		v.mu.Lock()
		v.dictating, v.dictated = command == "dictate", false
		v.mu.Unlock()
		logf("Dictation is %s.", map[bool]string{true: "on: what you say is typed", false: "off"}[command == "dictate"])
	}
}

// unfinished are words that something has to follow.
var unfinished = wordSet("a an and at because but by for from i if in into is my of on or so that the then to um uh er with und oder der die das et le la les y el los")

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

// patience is how long to wait for more after the last word.
func patience(text string, said []string) time.Duration {
	if unfinished[said[len(said)-1]] {
		return thinkingPause
	}
	if strings.ContainsAny(text[len(strings.TrimRight(text, ".!?。！？")):], ".!?。！？") && len(said) > 2 {
		return sentencePause
	}
	return pauseLength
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
	"quiet": "quiet", "be quiet": "quiet", "shush": "quiet", "stop talking": "quiet",
	"stop listening": "mute", "microphone off": "mute", "go to sleep": "mute",
	"start dictation": "dictate", "take dictation": "dictate",
	"stop dictation": "dictated", "end dictation": "dictated",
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

// MARK: Sentences

// splitter cuts text that arrives in pieces into sentences to speak. It leaves
// out code, which nobody wants to hear.
type splitter struct {
	text string // not given out yet
	code bool   // inside a block of code
}

// longSentence is where a sentence is cut even without an end.
const longSentence = 240

func (s *splitter) add(piece string) (sentences []string) {
	s.text += piece
	for {
		end := sentenceEnd(s.text)
		if end == 0 {
			return sentences
		}
		if next := s.take(end); next != "" {
			sentences = append(sentences, next)
		}
	}
}

func (s *splitter) rest() string { return s.take(len(s.text)) }

func (s *splitter) take(end int) string {
	next := strings.TrimSpace(s.text[:end])
	s.text = s.text[end:]
	if strings.HasPrefix(next, "```") {
		s.code = !s.code
		return ""
	}
	if s.code || len(spokenWords(next)) == 0 {
		return ""
	}
	return next
}

// sentenceEnd is where the first whole sentence ends, or 0. An end only counts
// once something follows it, or "3.5" would be two.
func sentenceEnd(text string) int {
	start := 0 // of the current word
	for index, symbol := range text {
		switch {
		case symbol == '\n':
			return index + 1
		case strings.ContainsRune("。！？", symbol):
			return index + len(string(symbol))
		case symbol == ' ':
			word := text[start:index]
			start = index + 1
			end := strings.TrimRight(word, `"”')*`)
			if index > longSentence || (strings.HasSuffix(end, "!") || strings.HasSuffix(end, "?") || strings.HasSuffix(end, "…")) {
				return index + 1
			}
			// "1.", "e.g." and "J." don't end a sentence.
			if stem, ok := strings.CutSuffix(end, "."); ok && len(stem) > 1 && !strings.Contains(stem, ".") && !abbreviations[strings.ToLower(stem)] {
				if strings.ContainsFunc(stem, unicode.IsLetter) || index > 8 {
					return index + 1
				}
			}
		}
	}
	return 0
}

var abbreviations = wordSet("mr mrs ms dr prof st vs etc approx no inc ltd co")
