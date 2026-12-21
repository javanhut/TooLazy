//go:build darwin

package desktop

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/agent"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/provider"
	"toolazy/src/internal/provider/providertest"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/voice"
	"toolazy/src/internal/voice/voicetest"
	"toolazy/src/internal/wire"
)

// TestEveryModelFormatDrivesTheMac takes each kind of server all the way: what the
// model answers has to end in a real click on the (simulated) Mac, with the paw
// beside the pointer, and in drawings that follow their subject and go away.
func TestEveryModelFormatDrivesTheMac(t *testing.T) {
	for name, test := range map[string]struct {
		provider, kind string
		call           func(name, arguments string) string
		text           func(string) string
	}{
		"OpenAI's format, streamed": {provider.OpenAI, "text/event-stream", providertest.StreamedCall, providertest.StreamedText},
		"OpenAI's format, whole": {provider.OpenAI, "application/json", providertest.WholeCall, func(text string) string {
			return `{"choices":[{"message":{"role":"assistant","content":` + providertest.Quoted(text) + `}}]}`
		}},
		"Claude": {provider.Claude, "text/event-stream", providertest.ClaudeCall, providertest.ClaudeText},
	} {
		t.Run(name, func(t *testing.T) {
			server := providertest.Script(t, test.kind, test.call("act", providertest.DoIt), test.call("show", providertest.Draw), test.call("show", `{"shapes":[]}`), test.text("All done. Anything else?"))
			fake := newFake()
			fake.frame = nil
			desktop := bench(t, fake, Options{Images: true})
			requests := 0
			chat, err := provider.New(test.provider, server.URL+"/v1", "any-model:8b", "", &requests)
			if err != nil {
				t.Fatal(err)
			}
			var drawn []mac.Mark
			var notes []mac.Mark
			agent := agent.New(chat, "any-model:8b", &requests, 10, func(name string, arguments map[string]any) tool.Result {
				result := CallTool(desktop, name, arguments)
				if name == "show" && len(fake.notes) > 0 {
					notes = fake.notes
					fake.now[sendButton] = mac.Info{Role: "AXButton", Label: "Send", Frame: mac.Rect{X: 300, Y: 400, W: 60, H: 20}, Enabled: true}
					desktop.marks.mu.Lock()
					desktop.marks.step(time.Now())
					drawn = desktop.marks.shown
					desktop.marks.mu.Unlock()
				}
				return result
			})
			mouth := &voicetest.Mouth{}
			agent.Speaker = &voice.Voice{Ear: &voicetest.Ear{}, Mouth: mouth, Session: session.New(nil), AloudAlways: true}
			text, err := agent.Run(context.Background(), "press Open, then show me Send")
			if err != nil || !strings.Contains(text, "All done.") {
				t.Fatalf("got %q, %v", text, err)
			}
			if got := fake.did("click"); len(got) != 1 || got[0] != "click {130 110}" {
				t.Errorf("clicked %q", got)
			}
			if want := []string{"at {130 110} after move {130 110}", "clicks {130 110} after click {130 110}"}; !reflect.DeepEqual(fake.paw, want) {
				t.Errorf("the paw showed %q", fake.paw)
			}
			if len(drawn) != 1 || drawn[0].Kind != mac.Circle || drawn[0].Area != (mac.Rect{X: 300, Y: 400, W: 60, H: 20}) {
				t.Errorf("the circle didn't follow the button: %+v", drawn)
			}
			if len(notes) != 1 || notes[0].Label != "Send it" || notes[0].Area.X != 200+60+12 || notes[0].Area.Y != 100 {
				t.Errorf("the note is at %+v", notes)
			}
			if last := fake.marks[len(fake.marks)-1]; len(last) != 0 || len(fake.notes) != 0 || fake.let == 0 {
				t.Errorf("left behind: %+v, %+v", last, fake.notes)
			}
			if got := mouth.All(); !reflect.DeepEqual(got, []string{"All done.", "Anything else?"}) {
				t.Errorf("said %q", got)
			}
			sent, _ := wire.Encode(server.Requests[1])
			if server.Requests[0]["model"] != "any-model:8b" || !strings.Contains(string(sent), "Clicked") || !strings.Contains(string(sent), "/9j/") {
				t.Errorf("the model wasn't told what happened, with a picture: %.300s", sent)
			}
			if thought := map[string]string{provider.OpenAI: `"reasoning_content":"hm"`, provider.Claude: `"signature":"s1"`}[test.provider]; !strings.Contains(string(sent), thought) {
				t.Errorf("its thinking wasn't sent back: %.600s", sent)
			}
		})
	}
}

// TestLocalModel has a real model on this Mac use the simulated one, in both
// formats its server speaks. It only runs when asked for, needs a model that's
// already there, and refuses one that doesn't provably run here:
//
//	TOOLAZY_LOCAL_MODEL=gemma4:latest go test -run LocalModel -v ./src/internal/desktop
func TestLocalModel(t *testing.T) {
	model := os.Getenv("TOOLAZY_LOCAL_MODEL")
	if model == "" {
		t.Skip("set TOOLAZY_LOCAL_MODEL to a model that's installed")
	}
	for _, kind := range []string{provider.OpenAI, provider.Claude} {
		t.Run(kind, func(t *testing.T) {
			home := provider.ResidenceOf(context.Background(), provider.OllamaURL, model)
			images, err := home.Suits(model)
			if err != nil || home.Locality != provider.OnThisMac {
				t.Fatal(home.Text, err)
			}
			fake := newFake()
			fake.answer = func() mac.Answer { return mac.Declined }
			desktop := New(Options{Images: images}, fake, session.New(nil))
			requests, drew := 0, false
			chat, err := provider.New(kind, provider.OllamaURL, model, "", &requests)
			if err != nil {
				t.Fatal(err)
			}
			agent := agent.New(chat, model, &requests, 12, func(name string, arguments map[string]any) tool.Result {
				result := CallTool(desktop, name, arguments)
				drew = drew || name == "show" && !result.IsError
				return result
			})
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			text, err := agent.Run(ctx, "Click the button called Open. After that, draw a circle around the button called Zoom for me, with a short label. Then you're done.")
			desktop.marks.put(nil, time.Time{})
			t.Logf("%s: %v\nsaid: %s\n%v", model, err, phrase.Clipped(text, 300), agent.Last)
			if clicks := fake.did("click"); len(clicks) == 0 || clicks[0] != "click {130 110}" || !drew {
				t.Errorf("clicked %q, drew %v", clicks, drew)
			}
		})
	}
}
