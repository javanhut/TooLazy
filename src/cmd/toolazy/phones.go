//go:build darwin

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"toolazy/src/internal/agent"
	"toolazy/src/internal/control"
	"toolazy/src/internal/desktop"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/remote"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
)

// phones connects the person's paired phones to this TooLazy. See docs/REMOTE.md.
type phones struct {
	server  *remote.Server
	session *session.Session
	// tell shows something on the Mac's screen.
	tell func(string)
	// ask puts a question on the Mac's screen, where only a click counts.
	ask func(title, detail, always string, cancelled func() bool) mac.Answer
	// asking is held during one, because there's room for one at a time.
	asking sync.Mutex

	// working is held while the engine is in use, whose calls must not overlap.
	working sync.Mutex
	engine  atomic.Pointer[desktop.Desktop]

	// locked is whether the screen was at lookedAt.
	looking  sync.Mutex
	locked   bool
	lookedAt time.Time

	awake sync.Mutex
	// keeper keeps the Mac from sleeping while phones may connect.
	keeper *exec.Cmd
}

const remoteSecret = "Remote access"

func newPhones(vault remote.Vault, session *session.Session, tell func(string)) *phones {
	p := &phones{session: session, tell: tell, ask: (&desktop.MacHost{}).Approve}
	p.server = remote.New(vault, p, remote.Port)
	return p
}

// claimPhones is whether this is the only TooLazy with remote access. The others share
// its keychain item and address. It lasts until this process ends.
func claimPhones(folder string) bool {
	if os.MkdirAll(folder, 0o700) != nil {
		return false
	}
	file, err := os.OpenFile(filepath.Join(folder, "remote.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false
	}
	if syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		file.Close()
		return false
	}
	phonesLock = file // or it would be closed, and with that let go of, once it's collected
	return true
}

var phonesLock *os.File

// MARK: What a phone can do

func (p *phones) Say(text string) { p.session.SayAway(text) }
func (p *phones) Stop()           { p.session.Stop() }
func (p *phones) Pause()          { p.session.Pause() }
func (p *phones) Resume()         { p.session.Resume() }
func (p *phones) StopAway()       { p.session.StopAway() }
func (p *phones) Tell(text string) {
	if p.tell != nil {
		p.tell(text)
	}
}

// Confirm asks at the Mac only. A phone never gets this question, so it can't let in
// another one, and neither can the AI: it can't click TooLazy's own windows.
func (p *phones) Confirm(title, detail string) bool {
	p.asking.Lock()
	defer p.asking.Unlock()
	return p.ask(title, detail, "", func() bool { return false }) == mac.Allowed
}

// Locked is whether the Mac's screen is locked, or this account isn't the one on it.
func (p *phones) Locked() bool {
	p.looking.Lock()
	defer p.looking.Unlock()
	if time.Since(p.lookedAt) > 2*time.Second {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		output, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-n", "Root", "-d1").Output()
		p.locked, p.lookedAt = err == nil && lockedIn(string(output)), time.Now()
	}
	return p.locked
}

func lockedIn(registry string) bool {
	return strings.Contains(registry, `"CGSSessionScreenIsLocked"=Yes`)
}

// Look is the newest picture of the screen, with only the apps the AI may see too.
func (p *phones) Look() ([]byte, error) {
	engine := p.engine.Load()
	if engine == nil {
		return nil, notice.Errorf("TooLazy is still starting.")
	}
	if picture := engine.Glimpse(); picture != nil {
		return picture, nil
	}
	if !p.working.TryLock() {
		return nil, notice.Errorf("There's no picture yet. Try again in a moment.")
	}
	defer p.working.Unlock()
	if err := engine.Capture(); err != nil {
		return nil, notice.Errorf("%s", phrase.Clipped(phrase.FirstLine(err.Error()), 300))
	}
	if picture := engine.Glimpse(); picture != nil {
		return picture, nil
	}
	return nil, notice.Errorf("There's no picture of the screen. TooLazy needs the Screen Recording permission for that.")
}

// Listening keeps the Mac from going to sleep by itself while phones may connect. Its
// display still turns off, and its screen still locks, as the person has set.
func (p *phones) Listening(on bool) {
	p.awake.Lock()
	defer p.awake.Unlock()
	if p.keeper != nil {
		p.keeper.Process.Kill()
		p.keeper.Wait()
		p.keeper = nil
	}
	if !on {
		return
	}
	keeper := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if err := keeper.Start(); err != nil {
		notice.Logf("This Mac may go to sleep, and then phones can't reach it: %v.", err)
		return
	}
	p.keeper = keeper
}

// MARK: What phones get to know

// show passes on what the menu bar shows, without what's dictated. The session is locked
// meanwhile.
func (p *phones) show(status mac.Status) {
	p.server.Show(stateFor(status))
}

func stateFor(status mac.Status) remote.State {
	state := remote.State{Activity: status.State, Task: undictated(status.Task), Paused: status.Paused}
	for _, waiting := range status.Queue {
		state.Queue = append(state.Queue, undictated(waiting))
	}
	return state
}

// undictated is a task without the text it types, if that's what it does.
func undictated(task string) string {
	if strings.HasPrefix(task, phrase.TypeOrder) {
		return phrase.TypeOrder + "…”"
	}
	return task
}

// started passes on a task given at the Mac. Dictation stays private: it's what the
// person types.
func (p *phones) started(task string) {
	if !p.session.Away() && !strings.HasPrefix(task, phrase.TypeOrder) {
		p.server.Message(remote.FromMac, task)
	}
}

func (p *phones) said(text string) { p.server.Message(remote.FromTooLazy, strings.TrimSpace(text)) }

// overheard passes a model's answers on to phones as well as to the person at the Mac.
type overheard struct {
	agent.Speaker
	phones *phones
	reply  strings.Builder
}

func (o *overheard) Begin() {
	o.reply.Reset()
	o.Speaker.Begin()
}

func (o *overheard) Hear(text string) {
	o.reply.WriteString(text)
	o.Speaker.Hear(text)
}

func (o *overheard) End(answer bool) {
	o.Speaker.End(answer)
	if answer {
		o.phones.said(o.reply.String())
	}
}

// awayNote tells the model who it's working for.
const awayNote = "The user is away from this Mac. They sent this from their phone and read your answer there, so say in words what they need to know instead of drawing or pointing on the screen."

// restrict sets the permission mode for a task. One from a phone always gets the
// strictest, without the apps that were allowed at the Mac: nobody is watching the screen.
func (p *phones) restrict(engine interface {
	SetPermissionMode(string)
	Distrust()
}, set string) {
	if p.session.Away() {
		engine.Distrust()
		set = desktop.Strict
	}
	engine.SetPermissionMode(set)
}

// MARK: Approval

// questionTime is how long a question stays open, as at the Mac.
const questionTime = 45 * time.Second

// awayHost is this Mac, whose questions a paired phone can answer too. phones is nil
// without remote access.
type awayHost struct {
	*desktop.MacHost
	phones *phones
}

func (h *awayHost) Approve(title, detail, always string, cancelled func() bool) mac.Answer {
	if h.phones == nil {
		return h.MacHost.Approve(title, detail, always, cancelled)
	}
	return h.phones.approve(title, detail, always, h.UserStopped(), cancelled)
}

// approve asks at the Mac and on the phones, and takes the first answer. Someone who
// stopped the AI at the Mac decides there whether it goes on.
func (p *phones) approve(title, detail, always string, stopped bool, cancelled func() bool) mac.Answer {
	p.asking.Lock()
	defer p.asking.Unlock()
	if stopped {
		return p.ask(title, detail, always, cancelled)
	}
	if p.session.Away() {
		always = "" // nor does it start with, or leave, any app that's allowed for good
	}
	question := p.server.Ask(title, detail, questionTime)
	defer question.Close()
	allowed, byPhone := false, false
	answer := p.ask(title, detail, always, func() bool {
		if cancelled() {
			return true
		}
		allowed, byPhone = question.Answered()
		return byPhone
	})
	switch {
	case !byPhone:
		return answer
	case allowed:
		return mac.Allowed // once: a phone can't allow an app for good
	}
	return mac.Declined
}

// using has one thing at a time use the engine.
func (p *phones) using(call tool.Caller) tool.Caller {
	return func(name string, arguments map[string]any) tool.Result {
		p.working.Lock()
		defer p.working.Unlock()
		return call(name, arguments)
	}
}

// attach has a worker's tasks, questions and answers reach phones.
func (p *phones) attach(worker *agent.Agent) {
	worker.Speaker = &overheard{Speaker: worker.Speaker, phones: p}
	situation := worker.Situation
	worker.Situation = func() string {
		if p.session.Away() {
			return strings.TrimSpace(awayNote + " " + situation())
		}
		return situation()
	}
}

// MARK: The person's settings

func (p *phones) state() *control.Remote {
	if p == nil {
		return nil
	}
	now := p.server.Status()
	state := &control.Remote{On: now.On, Address: now.Address, Problem: now.Problem, Pairing: now.Pairing, Phones: []control.Phone{}}
	for _, one := range now.Phones {
		state.Phones = append(state.Phones, control.Phone{ID: one.ID, Name: one.Name, Seen: one.Seen, Connected: one.Connected})
	}
	return state
}

func (p *phones) change(change control.RemoteChange) (link string, err error) {
	switch change.Do {
	case "on":
		err = p.server.TurnOn(change.Listen)
	case "off":
		err = p.server.TurnOff()
	case "pair":
		link, err = p.server.Pair()
	case "unpair":
		p.server.StopPairing()
	case "remove":
		err = p.server.Revoke(change.Phone)
	default:
		err = errors.New("unknown order " + change.Do)
	}
	return link, err
}
