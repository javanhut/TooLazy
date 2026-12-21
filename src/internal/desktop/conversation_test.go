//go:build darwin

package desktop

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"toolazy/src/internal/agent"
	"toolazy/src/internal/provider"
	"toolazy/src/internal/provider/providertest"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/voice"
	"toolazy/src/internal/voice/voicetest"
	"toolazy/src/internal/wire"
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
	ear     *voicetest.Ear
	mouth   *voicetest.Mouth
	session *session.Session
	voice   *voice.Voice
	agent   *agent.Agent
	ended   chan error
}

func converse(t *testing.T, address string) *conversation {
	t.Helper()
	c := &conversation{fake: newFake(), ear: &voicetest.Ear{}, mouth: &voicetest.Mouth{}, session: session.New(nil), ended: make(chan error, 1)}
	desktop := bench(t, c.fake, Options{})
	desktop.session = c.session
	c.voice = &voice.Voice{Ear: c.ear, Mouth: c.mouth, Session: c.session}
	requests := 0
	c.agent = agent.New(provider.NewOpenAI(address, "m", "", "", &requests), "m", &requests, 10, func(name string, arguments map[string]any) tool.Result {
		return CallTool(desktop, name, arguments)
	})
	c.agent.Session, c.agent.Speaker = c.session, c.voice
	go func() { c.ended <- agent.Work(c.agent, c.session, "", desktop.Quick, c.voice.Say) }()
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
func (c *conversation) say(text string) { c.ear.Hear(text, time.Now()) }

func TestSpokenOrderWithoutAModel(t *testing.T) {
	c := converse(t, "http://127.0.0.1:1") // nothing is there: a plain command needs no model
	c.say("Click open.")
	eventually(t, "a click", func() bool { return len(c.fake.did("click")) == 1 })
	eventually(t, "an answer", func() bool { return len(c.mouth.All()) == 1 })
	if got := c.mouth.All()[0]; got != `Clicked Button "Open"` {
		t.Errorf("said %q", got)
	}
	if !c.voice.Listening() || !c.ear.On {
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
		decoded, _ := wire.Decode(body)
		asked = append(asked, decoded.(map[string]any))
		w.Header().Set("Content-Type", "text/event-stream")
		switch len(asked) {
		case 1:
			io.WriteString(w, providertest.StreamedCall("act", providertest.DoIt))
		case 2: // a long answer that doesn't end by itself
			fmt.Fprint(w, providertest.Events(`{"choices":[{"delta":{"content":"I opened it for you. Now I will tell you a very long story"}}]}`))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			gaveUp <- time.Now()
		default:
			io.WriteString(w, providertest.StreamedText("Okay, done."))
		}
	}))
	defer server.Close()
	c := converse(t, server.URL)
	c.say("Please open my document for me.")
	eventually(t, "a click", func() bool { return len(c.fake.did("click")) == 1 })
	// The first sentence is spoken although the answer is far from complete.
	eventually(t, "the first sentence", func() bool { return reflect.DeepEqual(c.mouth.All(), []string{"I opened it for you."}) })
	c.mouth.SpeakTo(len("I opened it"))

	spoke := time.Now()
	c.ear.Hear("no wait I meant the other one", spoke.Add(-voice.PauseLength)) // and has already fallen silent
	cut := <-gaveUp
	t.Logf("from the end of an interruption to dropping the model's reply: %v (plus up to %v of silence to be sure they're done)", cut.Sub(spoke), voice.PauseLength)
	eventually(t, "the next answer", func() bool { return len(c.mouth.All()) == 2 })
	if !c.mouth.Hushed {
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

func TestSpokenDictationTypesWithoutModel(t *testing.T) {
	c := converse(t, "http://127.0.0.1:1")
	c.ear.Hear("Start dictation.", time.Time{})
	eventually(t, "entering dictation", func() bool { text, _ := c.ear.Heard(); return text == "" })
	const want = "The sloth is typing."
	c.ear.Hear(want, time.Time{})
	eventually(t, "typing the transcript", func() bool { return len(c.fake.did("type ")) == len(want) })
	got := ""
	for _, entry := range c.fake.did("type ") {
		got += entry[len("type "):]
	}
	if got != want {
		t.Fatalf("typed %q", got)
	}
}
