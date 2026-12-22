//go:build darwin

package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rsc.io/qr"

	"toolazy/src/internal/agent"
	"toolazy/src/internal/control"
	"toolazy/src/internal/desktop"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/remote"
	"toolazy/src/internal/session"
)

type memory struct{ value string }

func (m *memory) Exists() bool            { return m.value != "" }
func (m *memory) Read() (string, error)   { return m.value, nil }
func (m *memory) Save(value string) error { m.value = value; return nil }

func testPhones(t *testing.T) *phones {
	p := newPhones(&memory{}, session.New(nil), nil)
	p.ask = func(string, string, string, func() bool) mac.Answer { return mac.Allowed }
	t.Cleanup(p.server.Close)
	return p
}

func TestRemoteIsOffByDefault(t *testing.T) {
	p := testPhones(t)
	p.server.Start()
	if now := p.state(); now.On || now.Address != "" || len(now.Phones) != 0 {
		t.Errorf("%+v", now)
	}
	if _, err := p.change(control.RemoteChange{Do: "pair"}); err == nil {
		t.Error("paired while it's off")
	}
	if _, err := (&live{}).Remote(control.RemoteChange{Do: "on"}); err == nil {
		t.Error("turned on where there's no remote access")
	}
	if (*phones)(nil).state() != nil {
		t.Error("claims to have remote access")
	}
}

// TestCodeFromTheMenu asks for a code as the menu bar app does, which takes the same
// click as the command, and ends it as when its window is closed.
func TestCodeFromTheMenu(t *testing.T) {
	p := testPhones(t)
	pairWire(t, p) // so it's on and listening
	mine := &live{phones: p}
	allowed := p.ask
	p.ask = func(_, _, _ string, _ func() bool) mac.Answer { return mac.Declined }
	if link, err := mine.Remote(control.RemoteChange{Do: "pair"}); err == nil || link != "" || p.state().Pairing {
		t.Errorf("gave a code without a click: %v", err)
	}
	p.ask = allowed
	if link, err := mine.Remote(control.RemoteChange{Do: "pair"}); err != nil || link == "" || !p.state().Pairing {
		t.Errorf("no code: %v", err)
	}
	if _, err := mine.Remote(control.RemoteChange{Do: "unpair"}); err != nil || p.state().Pairing {
		t.Errorf("the code still works: %v", err)
	}
}

// TestRemoteNeedsAClick turns nothing on unless someone at the Mac agrees, also if a
// program or the AI itself asks for it.
func TestRemoteNeedsAClick(t *testing.T) {
	p := testPhones(t)
	for _, answer := range []mac.Answer{mac.Declined, mac.AllowedAlways} {
		p.ask = func(string, string, string, func() bool) mac.Answer { return answer }
		if _, err := p.change(control.RemoteChange{Do: "on", Listen: "127.0.0.1"}); err == nil || p.state().On {
			t.Error("turned on without a click on Allow")
		}
	}
	for _, address := range []string{"0.0.0.0", "8.8.8.8"} {
		p.ask = func(string, string, string, func() bool) mac.Answer { t.Error("asked"); return mac.Allowed }
		if _, err := p.change(control.RemoteChange{Do: "on", Listen: address}); err == nil {
			t.Errorf("would listen on %s", address)
		}
	}
}

// TestPhoneTasksAreStrict keeps every question for a task from a phone, whatever the
// person set for tasks at the Mac.
func TestPhoneTasksAreStrict(t *testing.T) {
	p := testPhones(t)
	p.session.Add("here")
	p.session.Next()
	var engine rules
	if p.restrict(&engine, desktop.Autonomous); engine != (rules{desktop.Autonomous, false}) {
		t.Errorf("at the Mac: %+v", engine)
	}
	p.session.Done()
	p.Say("there")
	p.session.Next()
	for _, set := range []string{desktop.Autonomous, desktop.Strict} { // Strict may have exceptions too
		engine = rules{}
		if p.restrict(&engine, set); engine != (rules{desktop.Strict, true}) {
			t.Errorf("from a phone: %+v", engine)
		}
	}
	p.ask = func(_, _, always string, _ func() bool) mac.Answer {
		if always != "" {
			t.Error("a phone's task could get an app allowed for good")
		}
		return mac.Declined
	}
	p.approve("Click?", "", "Always", false, func() bool { return false })
}

type rules struct {
	mode       string
	distrusted bool
}

func (r *rules) SetPermissionMode(mode string) { r.mode = mode }
func (r *rules) Distrust()                     { r.distrusted = true }

func TestApprovalAtTheMac(t *testing.T) {
	p := testPhones(t)
	for _, want := range []mac.Answer{mac.Allowed, mac.Declined, mac.AllowedAlways} {
		p.ask = func(string, string, string, func() bool) mac.Answer { return want }
		if got := p.approve("Send?", "", "Always", false, func() bool { return false }); got != want {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	// Stopping the AI closes the question without a yes.
	p.ask = func(_, _, _ string, cancelled func() bool) mac.Answer {
		if !cancelled() {
			t.Error("not cancelled")
		}
		return mac.Declined
	}
	if got := p.approve("Send?", "", "", false, func() bool { return true }); got != mac.Declined {
		t.Errorf("got %v", got)
	}
}

func TestLockedScreen(t *testing.T) {
	for registry, want := range map[string]bool{
		`"IOConsoleUsers" = ({"CGSSessionScreenIsLocked"=Yes,"kCGSSessionOnConsoleKey"=Yes})`: true,
		`"IOConsoleUsers" = ({"kCGSSessionOnConsoleKey"=Yes})`:                                false,
	} {
		if lockedIn(registry) != want {
			t.Errorf("%s", registry)
		}
	}
}

type quiet struct{}

func (quiet) Begin()          {}
func (quiet) Hear(string)     {}
func (quiet) End(bool)        {}
func (quiet) Reached() string { return "" }

// TestAwayNote tells the model that the person can't see the screen, only when so.
func TestAwayNote(t *testing.T) {
	p := testPhones(t)
	worker := &agent.Agent{Speaker: quiet{}, Situation: func() string { return "Notes is open." }}
	p.attach(worker)
	if got := worker.Situation(); got != "Notes is open." {
		t.Error(got)
	}
	p.Say("there")
	p.session.Next()
	if got := worker.Situation(); !strings.Contains(got, "phone") || !strings.HasSuffix(got, "Notes is open.") {
		t.Error(got)
	}
}

// TestKeepsAwake holds off sleep only while phones may connect.
func TestKeepsAwake(t *testing.T) {
	p := testPhones(t)
	p.Listening(true)
	keeper := p.keeper
	p.Listening(true)
	if keeper == nil || keeper.ProcessState == nil {
		t.Error("started a second one beside the first")
	}
	p.Listening(false)
	if p.keeper != nil {
		t.Error("still awake")
	}
}

func TestOneTooLazyHasRemoteAccess(t *testing.T) {
	folder := t.TempDir()
	if !claimPhones(folder) {
		t.Fatal("couldn't have it")
	}
	defer phonesLock.Close()
	held := phonesLock
	if claimPhones(folder) {
		t.Error("two have it")
	}
	if phonesLock != held {
		t.Error("lost the lock")
	}
	info, err := os.Stat(filepath.Join(folder, "remote.lock"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, %v", info, err)
	}
}

func TestRemoteCommand(t *testing.T) {
	for _, arguments := range []string{"nonsense", "remove", "on extra", "off --link", "pair --listen 10.0.0.1", "on --listen"} {
		if err := remoteOrder(strings.Fields(arguments), os.Stdout); err == nil {
			t.Errorf("took %q", arguments)
		}
	}
	seen := time.Now()
	for want, state := range map[string]control.Remote{
		"Remote access is off.\nNo phones are paired.":                          {},
		"Remote access is on, at 100.80.0.2:8717.\n  Pixel (connected)":         {On: true, Address: "100.80.0.2:8717", Phones: []control.Phone{{Name: "Pixel", Seen: seen, Connected: true}}},
		"Remote access is on, but not reachable yet: x.\nNo phones are paired.": {On: true, Problem: "x"},
	} {
		if got := describeRemote(state); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestDrawCode(t *testing.T) {
	code, err := qr.Encode("toolazy://pair?a=100.80.0.2", qr.L)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(drawCode(code.Size, code.Black), "\n"), "\n")
	if len(lines) != (code.Size+9)/2 {
		t.Errorf("%d lines for %d rows", len(lines), code.Size)
	}
}

// TestRemoteTestProgram keeps the stand-in for the Android tests building.
func TestRemoteTestProgram(t *testing.T) {
	if output, err := exec.Command("go", "vet", "toolazy/src/internal/remote/remotetest").CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, output)
	}
}

var _ remote.Owner = (*phones)(nil)

// wirePhone is a paired phone, as far down as its bytes.
type wirePhone struct {
	id, mac  string
	approver *ecdsa.PrivateKey
	conn     *tls.Conn
	lines    *bufio.Scanner
	seq      int
}

func (w *wirePhone) send(line map[string]any) {
	w.seq++
	line["seq"] = w.seq
	data, _ := json.Marshal(line)
	w.conn.Write(append(data, '\n'))
}

// wait returns the first line with this field.
func (w *wirePhone) wait(t *testing.T, field string) map[string]any {
	t.Helper()
	for w.lines.Scan() {
		var line map[string]any
		json.Unmarshal(w.lines.Bytes(), &line)
		if line[field] != nil {
			return line
		}
	}
	t.Fatalf("no %s: %v", field, w.lines.Err())
	return nil
}

func pairWire(t *testing.T, p *phones) *wirePhone {
	t.Helper()
	if _, err := p.change(control.RemoteChange{Do: "on", Listen: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	link := ""
	for deadline := time.Now().Add(5 * time.Second); link == ""; time.Sleep(5 * time.Millisecond) {
		var err error
		if link, err = p.change(control.RemoteChange{Do: "pair"}); err != nil && time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	code, _ := url.Parse(link)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	approver, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1)}
	der, _ := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	public, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	id := sha256.Sum256(public)
	made := &wirePhone{id: hex.EncodeToString(id[:]), mac: code.Query().Get("k"), approver: approver}
	dial := func() {
		conn, err := tls.Dial("tcp", code.Query().Get("a"), &tls.Config{InsecureSkipVerify: true, NextProtos: []string{remote.Protocol},
			Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		conn.SetDeadline(time.Now().Add(10 * time.Second))
		made.conn, made.lines, made.seq = conn, bufio.NewScanner(conn), 0
	}
	dial()
	approval, _ := x509.MarshalPKIXPublicKey(&approver.PublicKey)
	made.send(map[string]any{"do": "pair", "secret": code.Query().Get("s"), "name": "Pixel", "approver": approval})
	if got := made.wait(t, "re"); got["type"] != "paired" {
		t.Fatalf("%v", got)
	}
	dial()
	made.send(map[string]any{"do": "hello"})
	made.wait(t, "re")
	return made
}

// TestApprovalFromAPhone goes all the way from a question to a signed answer, and back
// to the engine. The bytes signed are written out here as docs/REMOTE.md has them.
func TestApprovalFromAPhone(t *testing.T) {
	p := testPhones(t)
	phone := pairWire(t, p)
	// Nobody is at the Mac: the question there ends only when it's cancelled.
	p.ask = func(_, _, _ string, cancelled func() bool) mac.Answer {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if cancelled() {
				return mac.Declined
			}
		}
		return mac.Declined
	}
	asked := make(chan mac.Answer, 1)
	for _, allow := range []bool{true, false} {
		go func() {
			asked <- p.approve("Allow the AI to click “Send”?", "In Mail.", "Always", false, func() bool { return false })
		}()
		question := phone.wait(t, "question")["question"].(map[string]any)
		length := func(text string) string { return string(binary.BigEndian.AppendUint64(nil, uint64(len(text)))) + text }
		said := sha256.Sum256([]byte(length(question["title"].(string)) + length(question["detail"].(string))))
		sum := sha256.Sum256([]byte("toolazy approval v1\n" + phone.mac + "\n" + phone.id + "\n" + question["id"].(string) + "\n" + hex.EncodeToString(said[:]) + "\nallow"))
		signature, _ := ecdsa.SignASN1(rand.Reader, phone.approver, sum[:])
		phone.send(map[string]any{"do": "answer", "question": question["id"], "allow": allow, "signature": signature})
		want := mac.Declined
		if allow {
			want = mac.Allowed // and never for good
		}
		if got := <-asked; got != want {
			t.Errorf("allow %v: got %v", allow, got)
		}
	}
	// Someone at the Mac pressed Escape twice: only they can let it go on.
	p.ask = func(string, string, string, func() bool) mac.Answer { return mac.Declined }
	before := p.server
	p.server = nil // which would crash if it were asked
	if got := p.approve("Let the AI continue?", "", "", true, func() bool { return false }); got != mac.Declined {
		t.Errorf("got %v", got)
	}
	p.server = before
}

// TestPhoneStops ends the task, whoever gave it.
func TestPhoneStops(t *testing.T) {
	p := testPhones(t)
	phone := pairWire(t, p)
	p.session.Add("at the Mac")
	ctx, _, _ := p.session.Next()
	phone.send(map[string]any{"do": "stop"})
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Error("still running")
	}
}

// TestDictationStaysPrivate shows phones that something is typed, but not what.
func TestDictationStaysPrivate(t *testing.T) {
	var shown mac.Status
	s := session.New(func(status mac.Status) { shown = status })
	secret := phrase.TypeOrder + "my secret " + strings.Repeat("and more ", 20) + "”"
	s.Add(secret)
	s.Next()
	s.Add("open Notes")
	s.Add(secret)
	got := stateFor(shown)
	if want := phrase.TypeOrder + "…”"; got.Task != want || !slices.Equal(got.Queue, []string{"open Notes", want}) {
		t.Errorf("%+v", got)
	}
	if !strings.Contains(shown.Task, "secret") || !strings.Contains(shown.Queue[1], "secret") {
		t.Error("the menu bar lost it too")
	}
}
