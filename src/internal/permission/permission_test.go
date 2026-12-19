package permission

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

// MARK: Permissions

type fakePrivacy struct {
	states   map[string]mac.Consent
	granting map[string]bool // what the person allows when asked
	log      []string
}

func (p *fakePrivacy) State(wanted Permission) mac.Consent { return p.states[wanted.Name] }

func (p *fakePrivacy) Ask(wanted Permission) {
	p.log = append(p.log, "ask "+wanted.Name)
	if p.granting[wanted.Name] {
		p.states[wanted.Name] = mac.Granted
	}
}

func (p *fakePrivacy) Settings(wanted Permission) { p.log = append(p.log, "settings "+wanted.page) }

func (p *fakePrivacy) Launcher() string { return "Terminal" }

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
		ready := SetUp(on, ToAct, 60*time.Millisecond, func(text string) { said = append(said, text) })
		if ready != test.ready || !reflect.DeepEqual(on.log, test.log) || !strings.Contains(strings.Join(said, "\n"), test.says) {
			t.Errorf("%s: ready %v, did %q, said %q", name, ready, on.log, said)
		}
	}
}
