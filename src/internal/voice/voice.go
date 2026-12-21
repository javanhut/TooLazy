//go:build darwin

// Package voice listens to the person, and speaks the model's replies.
package voice

import (
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/session"
)

// Ear turns what the microphone picks up into text.
type Ear interface {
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

// Mouth speaks aloud, one thing after another.
type Mouth interface {
	// Say queues something to speak and returns its number, counted from 1.
	Say(text string) int
	// Hush stops speaking and forgets what's queued.
	Hush()
	Saying() bool
	// Position is what is being spoken, or was last, and how many of its
	// characters have been.
	Position() (number, characters int)
}

// Voice turns what the person says into tasks and commands, as they speak, and
// speaks the model's replies while they arrive. The person can always interrupt:
// talking over the AI silences it, and "stop" doesn't wait for the end of a
// sentence. It can't approve anything. That takes a click, because anyone, or any
// video, can say "allow".
type Voice struct {
	Ear     Ear
	Mouth   Mouth
	Session *session.Session
	// AloudAlways is whether replies are spoken even while the microphone is off.
	// Otherwise they're only shown then.
	AloudAlways bool
	// OnScreenOnly shows answers without scheduling synthesis.
	OnScreenOnly bool
	displayed    strings.Builder
	// aloudNext, unless nil, is what SetAloud wants from the next reply on.
	aloudNext *bool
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

	// Caption shows what the AI says, not what it heard. It may be nil.
	Caption func(text string)
}

type sentence struct {
	number int
	text   string
}

const (
	// PauseLength is the silence that ends what someone is saying.
	PauseLength = 900 * time.Millisecond
	// sentencePause is the same after what sounds like a whole sentence, and
	// thinkingPause after a word that has to be followed by something.
	sentencePause = 550 * time.Millisecond
	thinkingPause = 1600 * time.Millisecond
	// commandPause is the same for a command, which mustn't be late.
	commandPause = 250 * time.Millisecond

	// speechLimit is how much of a reply is spoken. Nobody wants a page read out.
	speechLimit = 600

	// remarkLength is how much of a reply is held back until it's complete. Until
	// then it can be a remark about the next step, which isn't worth showing, and
	// those are short. A longer reply is an answer, and appears as it's written.
	remarkLength = 240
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
		v.Ear.Close()
		v.mu.Lock()
		v.on, v.dictating = false, false
		v.mu.Unlock()
		v.Session.SetMicrophone(false)
		notice.Logf("The microphone is off.")
		return nil
	}
	echoes, err := v.Ear.Open()
	if err != nil {
		return err
	}
	v.mu.Lock()
	v.on, v.echoes = true, echoes
	v.round++
	round := v.round
	v.mu.Unlock()
	v.Session.SetMicrophone(true)
	notice.Logf("Microphone on. Say a task, or focus a text field and say “start dictation”. Say “stop dictation” to return to commands or “stop listening” to mute.")
	go v.run(round)
	return nil
}

// SetAloud turns speaking replies on or off, from the next reply on. Off also ends
// what's being spoken. The microphone starts over, because its echo cancelling
// depends on whether anything is played.
func (v *Voice) SetAloud(on bool) error {
	v.switching.Lock()
	defer v.switching.Unlock()
	if !on {
		v.Hush()
	}
	v.mu.Lock()
	v.aloudNext = &on
	listening := v.on
	v.mu.Unlock()
	if !listening {
		return nil
	}
	v.Ear.Close()
	echoes, err := v.Ear.Open()
	v.mu.Lock()
	v.on, v.echoes = err == nil, echoes
	v.round++
	round := v.round
	v.mu.Unlock()
	if err != nil {
		v.Session.SetMicrophone(false)
		return err
	}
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
	for checked := time.Now(); current(); time.Sleep(12 * time.Millisecond) {
		v.listen(time.Now())
		if time.Since(checked) > time.Second {
			checked = time.Now()
			if err := v.Ear.Problem(); err != nil {
				notice.Logf("Stopped listening: %v. You can still type.", err)
				v.SetListening(false)
				if v.Caption != nil {
					v.Caption(err.Error())
				}
				return
			}
		}
	}
}

// MARK: Speaking

// Say speaks something that isn't part of a model's reply.
func (v *Voice) Say(text string) {
	v.Begin()
	v.Hear(text)
	v.End(true)
}

// Begin starts a new reply. The end of the one before may still be playing.
func (v *Voice) Begin() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.aloudNext != nil {
		v.AloudAlways, v.OnScreenOnly, v.aloudNext = *v.aloudNext, !*v.aloudNext, nil
	}
	v.displayed.Reset()
	v.earlier = append(v.earlier, v.sentences...)
	v.earlier = v.earlier[max(0, len(v.earlier)-20):]
	v.sentences, v.splitter, v.muted, v.reached, v.length = nil, splitter{}, false, "", 0
}

// Hear takes the next piece of a reply. Each sentence is spoken once it's complete.
func (v *Voice) Hear(text string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.OnScreenOnly {
		if !v.muted {
			v.displayed.WriteString(text)
			if utf8.RuneCountInString(v.displayed.String()) > remarkLength {
				v.show(v.displayed.String())
			}
		}
		return
	}
	for _, sentence := range v.splitter.add(text) {
		v.speak(sentence)
	}
}

// End shows or speaks what's left of a reply. On the screen, a remark that isn't
// the answer goes away again.
func (v *Voice) End(answer bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.OnScreenOnly {
		text := v.displayed.String()
		switch long := utf8.RuneCountInString(text) > remarkLength; {
		case v.muted:
		case answer && strings.TrimSpace(text) != "":
			v.show(text)
		case !answer && long:
			v.show("")
		}
		return
	}
	if rest := v.splitter.rest(); rest != "" {
		v.speak(rest)
	}
}

func (v *Voice) show(text string) {
	if v.Caption != nil {
		v.Caption(plain.Replace(text))
	}
}

// plain takes out the marks of Markdown, which are neither said nor shown.
var plain = strings.NewReplacer("`", "", "*", "", "#", "")

// speak queues one sentence. The caller holds the lock.
func (v *Voice) speak(text string) {
	text = phrase.OneLine(plain.Replace(text))
	if v.muted || text == "" {
		return
	}
	if v.Caption != nil {
		v.Caption(text)
	}
	if !v.on && !v.AloudAlways {
		v.sentences = append(v.sentences, sentence{0, text}) // shown is as good as said
		return
	}
	if v.length > speechLimit {
		return
	}
	if v.length += len([]rune(text)); v.length > speechLimit {
		text = phrase.Clipped(text, 200) + " There's more, in writing."
	}
	v.sentences = append(v.sentences, sentence{v.Mouth.Say(text), text})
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
	if v.OnScreenOnly {
		return v.displayed.String()
	}
	number, characters := v.Mouth.Position()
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
	v.Mouth.Hush()
}

// aloud is the words of everything that may be coming out of the loudspeaker.
func (v *Voice) aloud() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var words []string
	for _, sentence := range append(v.earlier[:len(v.earlier):len(v.earlier)], v.sentences...) {
		words = append(words, phrase.Words(sentence.text)...)
	}
	return words
}

// MARK: Listening

// listen acts on what has been heard by now.
func (v *Voice) listen(now time.Time) {
	text, at := v.Ear.Heard()
	said := phrase.Words(text)
	if len(said) == 0 {
		return
	}
	quiet := now.Sub(at)
	command := spokenCommand(said)
	if v.Mouth.Saying() {
		v.mu.Lock()
		echoes := v.echoes
		v.mu.Unlock()
		// Local final transcripts were already filtered against the audio playing
		// at capture time, and so were those without a time.
		_, screened := v.Ear.(interface{ screensEcho() })
		if !screened && !at.IsZero() && (isEcho(said, v.aloud()) || command == "" && echoes) {
			if quiet >= PauseLength {
				v.Ear.Next()
			}
			return
		}
		v.Hush()
	}
	if command != "" && quiet >= commandPause {
		v.Ear.Next()
		notice.Logf("Heard: %s", text)
		v.obey(command)
		return
	}
	if quiet < patience(text, said) {
		return
	}
	v.Ear.Next()
	notice.Logf("Heard: %s", text)
	if order, ok := v.dictation(text); ok {
		// Queue each phrase even while the previous one is being typed. Say
		// would interrupt the current task and pass the phrase to the model.
		v.Session.Add(order)
	} else {
		v.Session.Say(text)
	}
}

// Considering is whether the person has stopped talking and it hasn't been acted on
// yet. Saying so at once tells them they were heard, while it's transcribed and
// any more they might say is waited for.
func (v *Voice) Considering() bool {
	if !v.Listening() {
		return false
	}
	if ear, ok := v.Ear.(interface{ Pending() bool }); ok {
		return ear.Pending()
	}
	text, at := v.Ear.Heard()
	return len(phrase.Words(text)) > 0 && time.Since(at) >= commandPause
}

// dictation turns what was said into an order to type it, if that's what the
// person wants. It goes through the same checks as any other typing.
func (v *Voice) dictation(text string) (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.dictating {
		return "", false
	}
	if v.dictated {
		text = " " + text
	}
	v.dictated = true
	return phrase.TypeOrder + text + "”", true
}

// Finish waits until everything has been said.
func (v *Voice) Finish() {
	for deadline := time.Now().Add(time.Minute); v.Mouth.Saying() && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
}

func (v *Voice) obey(command string) {
	switch command {
	case "stop":
		v.Session.Stop()
	case "pause":
		v.Session.Pause()
		notice.Logf("Paused. Say “resume” to continue or “stop” to clear the queue.")
	case "resume":
		v.Session.Resume()
		notice.Logf("Resumed.")
	case "quiet": // it's silent by now
	case "mute":
		v.SetListening(false)
	case "dictate", "dictated":
		v.mu.Lock()
		v.dictating, v.dictated = command == "dictate", false
		v.mu.Unlock()
		notice.Logf("Dictation is %s.", map[bool]string{true: "on: what you say is typed", false: "off"}[command == "dictate"])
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
	return PauseLength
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
	if s.code || len(phrase.Words(next)) == 0 {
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
