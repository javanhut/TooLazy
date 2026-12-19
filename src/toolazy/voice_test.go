package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

// eventually waits for something to become true.
func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !is(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}
	}
}

// conversation is everything between the microphone, the model, the Mac and the
// loudspeaker, with only those four simulated.
type conversation struct {
	fake    *fakeMac
	ear     *fakeEar
	mouth   *fakeMouth
	session *Session
	voice   *Voice
	agent   *Agent
	ended   chan error
}

func converse(t *testing.T, address string) *conversation {
	t.Helper()
	c := &conversation{fake: newFake(), ear: &fakeEar{}, mouth: &fakeMouth{}, session: newSession(nil), ended: make(chan error, 1)}
	desktop := bench(t, c.fake, Options{})
	desktop.session = c.session
	c.voice = &Voice{ear: c.ear, mouth: c.mouth, session: c.session}
	requests := 0
	c.agent = newAgent(newOpenAIChat(address, "m", "", "", &requests), "m", &requests, 10, func(name string, arguments map[string]any) ToolResult {
		return callTool(desktop, name, arguments)
	})
	c.agent.session, c.agent.speaker = c.session, c.voice
	go func() { c.ended <- work(c.agent, c.session, "", desktop.Quick, c.voice.say) }()
	if err := c.voice.SetListening(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.voice.SetListening(false)
		c.session.Stop()
		c.session.Close()
		<-c.ended
	})
	return c
}

// say is the person saying something and then falling silent.
func (c *conversation) say(text string) { c.ear.hear(text, time.Now()) }

func TestSpokenOrderWithoutAModel(t *testing.T) {
	c := converse(t, "http://127.0.0.1:1") // nothing is there: a plain command needs no model
	c.say("Click open.")
	eventually(t, "a click", func() bool { return len(c.fake.did("click")) == 1 })
	eventually(t, "an answer", func() bool { return len(c.mouth.all()) == 1 })
	if got := c.mouth.all()[0]; got != `Clicked Button "Open"` {
		t.Errorf("said %q", got)
	}
	if !c.voice.Listening() || !c.ear.open {
		t.Error("stopped listening after one order")
	}
}

// TestVoiceConversationDrivesTheMac is voice in, action, voice out; then talking
// over the answer, which has to reach the model while it's still speaking.
func TestVoiceConversationDrivesTheMac(t *testing.T) {
	var asked []map[string]any
	gaveUp := make(chan time.Time, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		decoded, _ := decode(body)
		asked = append(asked, decoded.(map[string]any))
		w.Header().Set("Content-Type", "text/event-stream")
		switch len(asked) {
		case 1:
			io.WriteString(w, streamedCall("act", doIt))
		case 2: // a long answer that doesn't end by itself
			fmt.Fprint(w, events(`{"choices":[{"delta":{"content":"I opened it for you. Now I will tell you a very long story"}}]}`))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			gaveUp <- time.Now()
		default:
			io.WriteString(w, streamedText("Okay, done."))
		}
	}))
	defer server.Close()
	c := converse(t, server.URL)
	c.say("Please open my document for me.")
	eventually(t, "a click", func() bool { return len(c.fake.did("click")) == 1 })
	// The first sentence is spoken although the answer is far from complete.
	eventually(t, "the first sentence", func() bool { return reflect.DeepEqual(c.mouth.all(), []string{"I opened it for you."}) })
	c.mouth.mu.Lock()
	c.mouth.reach = len("I opened it")
	c.mouth.mu.Unlock()

	spoke := time.Now()
	c.ear.hear("no wait I meant the other one", spoke.Add(-pauseLength)) // and has already fallen silent
	cut := <-gaveUp
	t.Logf("from the end of an interruption to dropping the model's reply: %v (plus up to %v of silence to be sure they're done)", cut.Sub(spoke), pauseLength)
	eventually(t, "the next answer", func() bool { return len(c.mouth.all()) == 2 })
	if !c.mouth.hushed {
		t.Error("talked on over the person")
	}
	messages := asked[2]["messages"].([]any)
	before, last := messages[len(messages)-2].(map[string]any), messages[len(messages)-1].(map[string]any)
	if before["role"] != "assistant" || before["content"] != "I opened it" {
		t.Errorf("the model thinks it said %v", before)
	}
	if last["content"] != "no wait I meant the other one" {
		t.Errorf("the model heard %v", last)
	}
}

func TestSpeakingUpEndsABatch(t *testing.T) {
	fake := newFake()
	desktop := bench(t, fake, Options{})
	desktop.session.Add("task")
	desktop.session.Next()
	fake.onDo = func(what string) {
		if strings.HasPrefix(what, "release") {
			desktop.session.Say("not that one")
		}
	}
	two := []Step{ClickStep{Target: Target{HasID: true, ID: openButton}, Count: 1}, ClickStep{Target: Target{HasID: true, ID: openButton}, Count: 1}}
	result, err := desktop.Act(two, false, 0)
	if err != nil || !result.IsError || len(fake.did("click")) != 1 || !strings.Contains(result.Text, "The user said something") {
		t.Errorf("%d clicks, %q, %v", len(fake.did("click")), result.Text, err)
	}
}

func TestQuickCommands(t *testing.T) {
	for text, want := range map[string]string{
		"scroll down":                   "scroll",
		"Scroll up a bit, please.":      "scroll",
		"press escape":                  "key 53",
		"switch to Other":               "open Other",
		"Open other.":                   "open Other",
		"click Open":                    "click {130 110}",
		typeOrder + "a”":                "type a",
		"type a letter to Sam":          "", // these are for the model
		"open the letter from Sam":      "",
		"click the third one":           "",
		"go over my notes":              "",
		"scroll down and press Open":    "",
		"why did you click Open before": "",
	} {
		fake := newFake()
		desktop := bench(t, fake, Options{})
		before := len(fake.done)
		_, done, err := desktop.Quick(text)
		did := strings.Join(fake.done[before:], "; ")
		if done != (want != "") || err != nil || !strings.Contains(did, want) || (want == "" && did != "") {
			t.Errorf("%q: done %v, %v, did %q", text, done, err, did)
		}
	}
	// It's no way around approvals, spoken or not.
	fake := newFake()
	if _, done, err := bench(t, fake, Options{}).Quick("click send"); !done || err == nil || len(fake.asked) != 1 || len(fake.did("click")) != 0 {
		t.Errorf("Send: done %v, %v, asked %q, did %q", done, err, fake.asked, fake.done)
	}
	// Which one is meant isn't ours to guess.
	fake = newFake()
	fake.elements[3].Label = "Open"
	if _, done, _ := bench(t, fake, Options{}).Quick("click open"); done || len(fake.did("click")) != 0 {
		t.Error("picked one of two buttons with the same name")
	}
}

func TestDictation(t *testing.T) {
	session := newSession(nil)
	ear := &fakeEar{}
	voice := &Voice{ear: ear, mouth: &fakeMouth{}, session: session}
	for _, heard := range []string{"start dictation", "Dear Sam,", "how are you?", "stop dictation", "open it"} {
		ear.hear(heard, time.Now().Add(-2*time.Second))
		voice.listen(time.Now())
	}
	if got := session.Waiting(); !reflect.DeepEqual(got, []string{"type “Dear Sam,”", "type “ how are you?”", "open it"}) {
		t.Errorf("got %q", got)
	}
}

func TestSentences(t *testing.T) {
	text := "I opened version 3.5 of it, e.g. the new one. Done!\n```go\nx := 1. Really?\n```\nShall I go on? " + strings.Repeat("word ", 60)
	want := []string{"I opened version 3.5 of it, e.g. the new one.", "Done!", "Shall I go on?"}
	for _, size := range []int{1, 7, len(text)} {
		var split splitter
		var got []string
		for rest := text; rest != ""; rest = rest[min(size, len(rest)):] {
			got = append(got, split.add(rest[:min(size, len(rest))])...)
		}
		got = append(got, split.rest())
		if len(got) != 5 || !reflect.DeepEqual(got[:3], want) {
			t.Errorf("in pieces of %d: %q", size, got)
		}
	}
}

func TestPatience(t *testing.T) {
	for text, want := range map[string]time.Duration{
		"Open the calendar.": sentencePause, "open the calendar": pauseLength, "open the calendar and": thinkingPause, "Yes.": pauseLength,
	} {
		if got := patience(text, spokenWords(text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// TestWidgetMicrophone covers what its button does, and that the state it shows is
// the microphone's own.
func TestWidgetMicrophone(t *testing.T) {
	session := newSession(nil)
	ear := &fakeEar{}
	sloth := &avatar{session: session, voice: &Voice{ear: ear, mouth: &fakeMouth{}, session: session}}
	look := func() mac.Widget { return sloth.widget(time.Now()) }
	if got := look(); got.Mood != mac.Asleep || got.Microphone {
		t.Errorf("at first: %+v", got)
	}
	ear.fails = errors.New("macOS hasn't granted Microphone access")
	sloth.toggleMicrophone()
	if got := look(); got.Microphone || !strings.Contains(got.Caption, "macOS hasn't granted") {
		t.Errorf("without permission: %+v", got)
	}
	ear.fails = nil
	sloth.toggleMicrophone()
	if got := look(); got.Mood != mac.Listening || !got.Microphone || got.Level != 0.5 || !ear.open {
		t.Errorf("after pressing it: %+v", got)
	}
	session.Add("work")
	session.Next()
	session.Doing(acting)
	if got := look(); got.Mood != mac.Acting || !got.Microphone || !got.Working {
		t.Errorf("while working: %+v", got)
	}
	session.Pause()
	if got := look(); got.Mood != mac.Paused || !got.Microphone {
		t.Errorf("paused: %+v", got)
	}
	session.Resume()
	sloth.toggleMicrophone()
	if got := look(); got.Microphone || ear.open {
		t.Errorf("after pressing it again: %+v", got)
	}
	session.Done()
	if got := look(); got.Mood != mac.Asleep {
		t.Errorf("at the end: %+v", got)
	}
}

// MARK: Permissions

type fakePrivacy struct {
	states   map[string]mac.Consent
	granting map[string]bool // what the person allows when asked
	log      []string
}

func (p *fakePrivacy) State(wanted permission) mac.Consent { return p.states[wanted.name] }
func (p *fakePrivacy) Ask(wanted permission) {
	p.log = append(p.log, "ask "+wanted.name)
	if p.granting[wanted.name] {
		p.states[wanted.name] = mac.Granted
	}
}
func (p *fakePrivacy) Settings(wanted permission) { p.log = append(p.log, "settings "+wanted.page) }
func (p *fakePrivacy) Launcher() string           { return "Terminal" }

func TestPermissionSetUp(t *testing.T) {
	const ax, screen = "Accessibility", "Screen Recording"
	for name, test := range map[string]struct {
		states   map[string]mac.Consent
		granting map[string]bool
		ready    bool
		log      []string
		says     string
	}{
		"all there":       {states: map[string]mac.Consent{ax: mac.Granted, screen: mac.Granted}, ready: true},
		"both allowed":    {granting: map[string]bool{ax: true, screen: true}, ready: true, log: []string{"ask " + ax, "ask " + screen}, says: "Terminal"},
		"only one needed": {states: map[string]mac.Consent{ax: mac.Granted}, granting: map[string]bool{screen: true}, ready: true, log: []string{"ask " + screen}},
		"no answer":       {states: map[string]mac.Consent{ax: mac.Granted}, log: []string{"ask " + screen, "settings ScreenCapture"}, says: "quit and reopen Terminal"},
		"denied before":   {states: map[string]mac.Consent{ax: mac.Refused}, log: []string{"settings Accessibility"}, says: "still off"},
	} {
		on := &fakePrivacy{states: test.states, granting: test.granting}
		if on.states == nil {
			on.states = map[string]mac.Consent{}
		}
		var said []string
		ready := setUp(on, toAct, 60*time.Millisecond, func(text string) { said = append(said, text) })
		if ready != test.ready || !reflect.DeepEqual(on.log, test.log) || !strings.Contains(strings.Join(said, "\n"), test.says) {
			t.Errorf("%s: ready %v, did %q, said %q", name, ready, on.log, said)
		}
	}
}
