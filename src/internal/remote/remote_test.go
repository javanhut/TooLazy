package remote

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeVault struct {
	mu    sync.Mutex
	value string
	fail  error
}

func (f *fakeVault) Exists() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.value != "" }
func (f *fakeVault) Read() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.value, f.fail
}
func (f *fakeVault) Save(value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail == nil {
		f.value = value
	}
	return f.fail
}

type fakeOwner struct {
	mu     sync.Mutex
	did    []string
	asked  []string
	refuse bool
	// during runs while the person at the Mac decides.
	during func(detail string)
	// saying runs as a task arrives, before it's taken.
	saying func()
}

func (f *fakeOwner) do(what string) { f.mu.Lock(); f.did = append(f.did, what); f.mu.Unlock() }
func (f *fakeOwner) all() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.did, ",")
}
func (f *fakeOwner) Say(text string) {
	if f.saying != nil {
		f.saying()
	}
	f.do("say " + text)
}
func (f *fakeOwner) Stop()                 { f.do("stop") }
func (f *fakeOwner) Pause()                { f.do("pause") }
func (f *fakeOwner) Resume()               { f.do("resume") }
func (f *fakeOwner) StopAway()             { f.do("stopaway") }
func (f *fakeOwner) Look() ([]byte, error) { return []byte("jpeg"), nil }
func (f *fakeOwner) Locked() bool          { return false }
func (f *fakeOwner) Tell(string)           {}
func (f *fakeOwner) Listening(bool)        {}
func (f *fakeOwner) Confirm(title, detail string) bool {
	f.mu.Lock()
	f.asked = append(f.asked, title+" "+detail)
	refuse, during := f.refuse, f.during
	f.mu.Unlock()
	if during != nil {
		during(detail)
	}
	return !refuse
}

// started is a server that listens on this computer only.
func started(t *testing.T) (*Server, *fakeOwner, *fakeVault) {
	t.Helper()
	owner, vault := &fakeOwner{}, &fakeVault{}
	server := New(vault, owner, 0)
	server.Start()
	if server.Status().On {
		t.Fatal("remote access is on by default")
	}
	if err := server.TurnOn("127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	eventually(t, "listening", func() bool { return server.Status().Address != "" })
	return server, owner, vault
}

func eventually(t *testing.T, what string, true_ func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !true_(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not %s in time", what)
		}
	}
}

// phone is a test's own idea of the app: it shares no code with the server.
type phone struct {
	cert     tls.Certificate
	id       string
	approver *ecdsa.PrivateKey
	conn     *tls.Conn
	reader   *bufio.Reader
	seq      uint64
}

func newPhone(t *testing.T) *phone {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	approver, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	made := &phone{approver: approver}
	made.cert, made.id = selfSigned(t, &key.PublicKey, key)
	return made
}

func selfSigned(t *testing.T, public, private any) (tls.Certificate, string) {
	t.Helper()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private}, fingerprint(leaf)
}

func (p *phone) config() *tls.Config {
	return &tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{p.cert}, NextProtos: []string{Protocol}, MinVersion: tls.VersionTLS13}
}

func (p *phone) dial(t *testing.T, server *Server) {
	t.Helper()
	conn, err := tls.Dial("tcp", server.Status().Address, p.config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	p.conn, p.reader, p.seq = conn, bufio.NewReader(conn), 0
}

func (p *phone) send(line map[string]any) uint64 {
	p.seq++
	line["seq"] = p.seq
	data, _ := json.Marshal(line)
	p.conn.Write(append(data, '\n'))
	return p.seq
}

func (p *phone) next() (reply, error) {
	var got reply
	line, err := p.reader.ReadBytes('\n')
	if err == nil {
		err = json.Unmarshal(line, &got)
	}
	return got, err
}

// until reads on to a line that fits.
func (p *phone) until(t *testing.T, what string, fits func(reply) bool) reply {
	t.Helper()
	for {
		got, err := p.next()
		if err != nil {
			t.Fatalf("no %s: %v", what, err)
		}
		if fits(got) {
			return got
		}
	}
}

func (p *phone) ask(t *testing.T, line map[string]any) reply {
	t.Helper()
	seq := p.send(line)
	return p.until(t, "answer", func(got reply) bool { return got.Re == seq })
}

func (p *phone) gone(t *testing.T) {
	t.Helper()
	for {
		_, err := p.next()
		var late net.Error
		if errors.As(err, &late) && late.Timeout() {
			t.Fatal("still connected")
		}
		if err != nil {
			return
		}
	}
}

func (p *phone) introduction(secret string) map[string]any {
	approver, _ := x509.MarshalPKIXPublicKey(&p.approver.PublicKey)
	return map[string]any{"do": "pair", "secret": secret, "name": "Pixel", "approver": approver}
}

func invitation(t *testing.T, server *Server) url.Values {
	t.Helper()
	link, err := server.Pair()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil || parsed.Scheme != "toolazy" || parsed.Host != "pair" {
		t.Fatal(link, err)
	}
	return parsed.Query()
}

func paired(t *testing.T, server *Server) *phone {
	t.Helper()
	made := newPhone(t)
	code := invitation(t, server)
	made.dial(t, server)
	if got := made.ask(t, made.introduction(code.Get("s"))); got.Type != "paired" {
		t.Fatalf("not paired: %+v", got)
	}
	made.gone(t)
	made.dial(t, server)
	if got := made.ask(t, map[string]any{"do": "hello"}); got.Type != "done" {
		t.Fatalf("no welcome: %+v", got)
	}
	return made
}

func (p *phone) sign(server *Server, asked *questionFor) []byte {
	sum := sha256.Sum256(approval(server.id, p.id, asked.ID, asked.Title, asked.Detail))
	signature, _ := ecdsa.SignASN1(rand.Reader, p.approver, sum[:])
	return signature
}

// MARK: How it's meant to work

func TestPairAndUse(t *testing.T) {
	server, owner, vault := started(t)
	owner.during = func(string) {}
	link := invitation(t, server)
	if link.Get("a") != server.Status().Address || link.Get("k") != server.id || len(link.Get("s")) != 64 {
		t.Errorf("code: %v", link)
	}
	me := paired(t, server)
	if got := server.Status().Phones; len(got) != 1 || got[0].Name != "Pixel" || !got[0].Connected || got[0].ID != me.id {
		t.Errorf("phones: %+v", got)
	}
	if !strings.Contains(vault.value, me.id) {
		t.Error("not kept")
	}
	for _, line := range []map[string]any{{"do": "say", "id": "1", "text": "open Notes"}, {"do": "pause"}, {"do": "resume"}, {"do": "stop"}, {"do": "ping"}} {
		if got := me.ask(t, line); got.Type != "done" {
			t.Errorf("%v: %+v", line, got)
		}
	}
	if got := me.ask(t, map[string]any{"do": "look"}); string(got.JPEG) != "jpeg" {
		t.Errorf("picture: %+v", got)
	}
	if owner.all() != "say open Notes,pause,resume,stop" {
		t.Error(owner.all())
	}
	server.Show(State{Activity: "Thinking", Task: "open Notes"})
	me.until(t, "state", func(got reply) bool { return got.State != nil && got.State.Activity == "Thinking" })
}

// TestMatchingNumber shows the same number at the Mac as the phone works out by itself.
func TestMatchingNumber(t *testing.T) {
	server, owner, _ := started(t)
	me, code := newPhone(t), invitation(t, server)
	approver, _ := x509.MarshalPKIXPublicKey(&me.approver.PublicKey)
	want, shown := matching(code.Get("k"), me.id, approver, code.Get("s")), ""
	owner.during = func(detail string) { shown = detail }
	me.dial(t, server)
	me.ask(t, me.introduction(code.Get("s")))
	if !strings.Contains(shown, want) || len(want) != 7 {
		t.Errorf("%q isn't in %q", want, shown)
	}
}

func TestMissedMessages(t *testing.T) {
	server, _, _ := started(t)
	me := paired(t, server)
	server.Message(FromTooLazy, "one")
	first := me.until(t, "message", func(got reply) bool { return got.Message != nil }).Message
	me.conn.Close()
	server.Message(FromTooLazy, "two")
	me.dial(t, server)
	me.ask(t, map[string]any{"do": "hello", "session": first.Session, "after": first.Number})
	if got := me.until(t, "message", func(got reply) bool { return got.Message != nil }); got.Message.Text != "two" {
		t.Errorf("got %+v", got.Message)
	}
	me.dial(t, server) // as after TooLazy started over, when the numbers mean nothing
	me.ask(t, map[string]any{"do": "hello", "session": "other", "after": 99})
	if got := me.until(t, "message", func(got reply) bool { return got.Message != nil }); got.Message.Text != "one" {
		t.Errorf("got %+v", got.Message)
	}
}

func TestStaysOnAfterRestart(t *testing.T) {
	server, owner, vault := started(t)
	me := paired(t, server)
	server.Close()
	again := New(vault, owner, 0)
	again.Start()
	defer again.Close()
	eventually(t, "listening again", func() bool { return again.Status().Address != "" })
	me.dial(t, again)
	if got := me.ask(t, map[string]any{"do": "hello"}); got.Type != "done" {
		t.Errorf("%+v", got)
	}
	if err := again.TurnOff(); err != nil {
		t.Fatal(err)
	}
	last := New(vault, owner, 0)
	last.Start()
	if last.Status().On {
		t.Error("on again after it was turned off")
	}
}

// MARK: Getting in

// refused is whether a client can't get so far as to have a request answered.
func refused(server *Server, config *tls.Config) bool {
	conn, err := tls.Dial("tcp", server.Status().Address, config)
	if err != nil {
		return true
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(conn, `{"seq":1,"do":"hello"}`+"\n")
	_, err = bufio.NewReader(conn).ReadByte()
	return err != nil
}

// forgive forgets failed attempts, so that each case is judged by itself.
func forgive(server *Server) {
	server.door.mu.Lock()
	defer server.door.mu.Unlock()
	clear(server.door.strikes)
}

func TestStrangersStayOut(t *testing.T) {
	server, owner, _ := started(t)
	paired(t, server)
	before := owner.all()
	stranger := newPhone(t)
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	rsaCert, _ := selfSigned(t, &rsaKey.PublicKey, rsaKey)
	for name, change := range map[string]func(*tls.Config){
		"an unknown key":   func(*tls.Config) {},
		"no certificate":   func(c *tls.Config) { c.Certificates = nil },
		"another kind":     func(c *tls.Config) { c.Certificates = []tls.Certificate{rsaCert} },
		"an older TLS":     func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 },
		"no protocol":      func(c *tls.Config) { c.NextProtos = nil },
		"another protocol": func(c *tls.Config) { c.NextProtos = []string{"h2"} },
	} {
		forgive(server)
		config := stranger.config()
		change(config)
		if !refused(server, config) {
			t.Errorf("let in %s", name)
		}
	}
	if owner.all() != before {
		t.Error(owner.all())
	}
}

// TestStolenCertificate has a paired phone's certificate, which isn't secret, with
// another key.
func TestStolenCertificate(t *testing.T) {
	server, _, _ := started(t)
	me := paired(t, server)
	thief, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	config := me.config()
	config.Certificates = []tls.Certificate{{Certificate: me.cert.Certificate, PrivateKey: thief}}
	if !refused(server, config) {
		t.Error("let in without the key")
	}
}

func TestWrongSecrets(t *testing.T) {
	server, owner, _ := started(t)
	code := invitation(t, server)
	asked := len(owner.asked)
	for range strikesMax {
		stranger := newPhone(t)
		stranger.dial(t, server)
		if got := stranger.ask(t, stranger.introduction(strings.Repeat("0", 64))); got.Type != "failed" {
			t.Errorf("%+v", got)
		}
	}
	if !refused(server, newPhone(t).config()) {
		t.Error("an address may go on guessing")
	}
	if len(owner.asked) != asked {
		t.Error("asked the person about a phone without the secret")
	}
	if _, ok := server.redeem(code.Get("s")); !ok {
		t.Error("others can end an invitation")
	}
}

func TestSecretWorksOnce(t *testing.T) {
	server, _, _ := started(t)
	code := invitation(t, server)
	if _, ok := server.redeem(code.Get("s")); !ok {
		t.Fatal("didn't work at all")
	}
	if _, ok := server.redeem(code.Get("s")); ok {
		t.Error("worked twice")
	}
	code = invitation(t, server)
	server.pairing.until = time.Now().Add(-time.Second)
	if _, ok := server.redeem(code.Get("s")); ok {
		t.Error("worked after its time")
	}
}

// TestCodeNoLongerShown ends a code early, and says at every point whether it works.
func TestCodeNoLongerShown(t *testing.T) {
	server, _, _ := started(t)
	check := func(when string, want bool) {
		t.Helper()
		if got := server.Status().Pairing; got != want {
			t.Errorf("%s: pairing is %v", when, got)
		}
	}
	check("at first", false)
	code := invitation(t, server)
	check("with a code", true)
	server.StopPairing()
	check("once it's closed", false)
	if _, ok := server.redeem(code.Get("s")); ok || !refused(server, newPhone(t).config()) {
		t.Error("the code still works")
	}
	forgive(server)
	server.redeem(invitation(t, server).Get("s"))
	check("once it's used", false)
	invitation(t, server)
	server.TurnOff()
	check("once it's off", false)
}

func TestPersonDeclines(t *testing.T) {
	server, owner, _ := started(t)
	code := invitation(t, server)
	owner.refuse = true
	if link, err := server.Pair(); !errors.Is(err, errDeclined) || link != "" {
		t.Errorf("showed a code without a click: %v", err)
	}
	me := newPhone(t)
	me.dial(t, server)
	if got := me.ask(t, me.introduction(code.Get("s"))); got.Type != "failed" {
		t.Errorf("%+v", got)
	}
	if len(server.Status().Phones) != 0 || !refused(server, me.config()) {
		t.Error("paired anyway")
	}
	server.TurnOff()
	if _, err := server.Pair(); err == nil {
		t.Error("showed a code while it's off")
	}
	if err := server.TurnOn("127.0.0.1"); !errors.Is(err, errDeclined) || server.Status().On {
		t.Errorf("turned on anyway: %v", err)
	}
}

// TestOffWhileDeciding has remote access turned off while the question is up.
func TestOffWhileDeciding(t *testing.T) {
	server, owner, _ := started(t)
	code := invitation(t, server)
	owner.during = func(string) { server.TurnOff() }
	me := newPhone(t)
	me.dial(t, server)
	me.send(me.introduction(code.Get("s")))
	me.gone(t)
	eventually(t, "asked", func() bool { return owner.all() != "" })
	if len(server.Status().Phones) != 0 {
		t.Error("paired anyway")
	}
}

func TestBadIntroductions(t *testing.T) {
	server, _, _ := started(t)
	me := newPhone(t)
	for _, line := range []string{
		"\n", "nonsense\n", `{"seq":2,"do":"pair"}` + "\n", `{"seq":1,"do":"say","id":"1","text":"open Notes"}` + "\n",
		strings.Repeat("x", introductionMax+8192),
	} {
		forgive(server)
		invitation(t, server)
		me.dial(t, server)
		io.WriteString(me.conn, line)
		me.gone(t)
	}
}

// MARK: Staying in

func TestReplay(t *testing.T) {
	server, owner, _ := started(t)
	me := paired(t, server)
	before := owner.all()
	for range 2 { // as after a lost answer
		me.ask(t, map[string]any{"do": "say", "id": "same", "text": "once"})
	}
	me.dial(t, server)
	me.ask(t, map[string]any{"do": "say", "id": "same", "text": "once"})
	if got := strings.TrimPrefix(owner.all(), before); got != "say once" && got != ",say once" {
		t.Errorf("ran %q", got)
	}
	io.WriteString(me.conn, `{"seq":1,"do":"stop"}`+"\n") // again
	me.gone(t)
	if strings.Contains(owner.all(), "stop") {
		t.Error("obeyed a repeated line")
	}
}

func TestBadRequests(t *testing.T) {
	server, owner, _ := started(t)
	me := paired(t, server)
	before := owner.all()
	for _, line := range []string{
		"nonsense\n", `{"seq":9,"do":"stop"}` + "\n", `{"seq":1,"do":"stop","extra":1}` + "\n", `{"seq":1,"do":"stop"}{"seq":2,"do":"stop"}` + "\n",
		strings.Repeat("x", requestMax+8192),
	} {
		me.dial(t, server)
		io.WriteString(me.conn, line)
		me.gone(t)
	}
	me.dial(t, server)
	for _, line := range []map[string]any{
		{"do": "camera_on"}, {"do": "set"}, {"do": "pair"}, {"do": "say", "id": "1"}, {"do": "say", "text": "no id"},
		{"do": "say", "id": "2", "text": strings.Repeat("é", taskMax+1)},
	} {
		if got := me.ask(t, line); got.Type != "failed" {
			t.Errorf("%v: %+v", line["do"], got)
		}
	}
	if owner.all() != before {
		t.Errorf("did %q", owner.all())
	}
}

func TestRemoving(t *testing.T) {
	server, owner, vault := started(t)
	me := paired(t, server)
	if err := server.Revoke("Nobody"); err == nil {
		t.Error("removed nobody")
	}
	if err := server.Revoke("Pixel"); err != nil {
		t.Fatal(err)
	}
	me.gone(t)
	if !refused(server, me.config()) || strings.Contains(vault.value, me.id) || !strings.Contains(owner.all(), "stopaway") {
		t.Errorf("still there, or its tasks are: %s", owner.all())
	}
}

// TestRemovedWhileAsking removes a phone just as its task arrives. The task must not be
// left behind.
func TestRemovedWhileAsking(t *testing.T) {
	server, owner, _ := started(t)
	me := paired(t, server)
	owner.saying = func() { server.Revoke("Pixel") }
	me.send(map[string]any{"do": "say", "id": "1", "text": "late"})
	me.gone(t)
	eventually(t, "cleaned up", func() bool { return strings.HasSuffix(owner.all(), "say late,stopaway") })
}

func TestTurningOffFromThePhone(t *testing.T) {
	server, owner, _ := started(t)
	me := paired(t, server)
	address := server.Status().Address
	if got := me.ask(t, map[string]any{"do": "off"}); got.Type != "done" {
		t.Errorf("%+v", got)
	}
	me.gone(t)
	if _, err := net.DialTimeout("tcp", address, time.Second); err == nil || server.Status().On || !strings.Contains(owner.all(), "stopaway") {
		t.Error("still on")
	}
}

// TestOffWithoutKeychain ends access even if that can't be saved.
func TestOffWithoutKeychain(t *testing.T) {
	server, _, vault := started(t)
	me := paired(t, server)
	vault.mu.Lock()
	vault.fail = errors.New("locked")
	vault.mu.Unlock()
	if err := server.TurnOff(); err == nil {
		t.Error("didn't say that it wasn't saved")
	}
	me.gone(t)
	if server.Status().On {
		t.Error("still on")
	}
	if err := server.TurnOn("127.0.0.1"); err == nil || server.Status().On {
		t.Error("on with a key that wasn't kept")
	}
}

func TestOneConnectionForEachPhone(t *testing.T) {
	server, _, _ := started(t)
	me := paired(t, server)
	old := *me
	me.dial(t, server)
	old.gone(t)
	if got := me.ask(t, map[string]any{"do": "ping"}); got.Type != "done" {
		t.Errorf("%+v", got)
	}
}

func TestUnusedPhonesExpire(t *testing.T) {
	server, _, _ := started(t)
	me := paired(t, server)
	server.mu.Lock()
	server.kept.Devices[0].Seen = time.Now().Add(-forgetAfter - time.Hour)
	server.mu.Unlock()
	if !refused(server, me.config()) {
		t.Error("let in a phone that wasn't used for months")
	}
}

// TestSeenIsKept saves that a phone is in use, also if it's back more often than that's
// saved.
func TestSeenIsKept(t *testing.T) {
	server, _, vault := started(t)
	me := paired(t, server)
	seen := func(ago time.Duration) {
		server.mu.Lock()
		server.kept.Devices[0].Seen = time.Now().Add(-ago)
		server.mu.Unlock()
	}
	seen(2 * time.Hour)
	if err := server.save(); err != nil {
		t.Fatal(err)
	}
	seen(time.Minute) // since then, without being saved
	before := time.Now()
	me.dial(t, server)
	eventually(t, "saved", func() bool {
		kept, err := load(vault)
		return err == nil && !kept.Devices[0].Seen.Before(before)
	})
}

// MARK: Approvals

func TestApproval(t *testing.T) {
	server, _, _ := started(t)
	me, other := paired(t, server), paired(t, server)
	put := func() (*Question, *questionFor) {
		asked := server.Ask("Allow the AI to click Send?", "In Mail.", time.Minute)
		t.Cleanup(asked.Close)
		return asked, me.until(t, "question", func(got reply) bool { return got.Question != nil }).Question
	}
	answer := func(asked *questionFor, signature []byte) string {
		return me.ask(t, map[string]any{"do": "answer", "question": asked.ID, "allow": true, "signature": signature}).Type
	}

	first, shown := put()
	changed := *shown
	changed.Detail = "In Notes."
	elsewhere := *other
	elsewhere.id = me.id
	for name, signature := range map[string][]byte{
		"none": nil, "nonsense": []byte("x"), "for other words": me.sign(server, &changed),
		"of another phone": other.sign(server, shown), "by another key": elsewhere.sign(server, shown),
	} {
		if answer(shown, signature) != "failed" {
			t.Errorf("took a signature: %s", name)
		}
	}
	if _, ok := first.Answered(); ok {
		t.Fatal("answered without a valid signature")
	}
	good := me.sign(server, shown)
	if answer(shown, good) != "done" {
		t.Error("refused a valid one")
	}
	if allow, ok := first.Answered(); !allow || !ok {
		t.Error("not allowed")
	}
	if answer(shown, good) != "failed" {
		t.Error("took it twice")
	}
	first.Close()

	second, shown := put()
	if answer(shown, good) != "failed" {
		t.Error("took the signature of an earlier question")
	}
	if got := me.ask(t, map[string]any{"do": "answer", "question": shown.ID, "allow": false}); got.Type != "done" {
		t.Errorf("no: %+v", got)
	}
	if allow, ok := second.Answered(); allow || !ok {
		t.Error("not declined")
	}
	second.Close()

	third, shown := put()
	third.Close() // answered at the Mac
	me.until(t, "closing", func(got reply) bool { return got.Closed == shown.ID })
	if answer(shown, me.sign(server, shown)) != "failed" {
		t.Error("took an answer after the one at the Mac")
	}
	late := server.Ask("Late?", "", -time.Second)
	defer late.Close()
	if late.settle(true) {
		t.Error("took an answer after its time")
	}
}

// MARK: Limits

func TestTooFast(t *testing.T) {
	server, owner, _ := started(t)
	me := paired(t, server)
	failed := 0
	for index := range 15 {
		if me.ask(t, map[string]any{"do": "say", "id": string(rune('a' + index)), "text": "x"}).Type == "failed" {
			failed++
		}
	}
	if failed < 3 || strings.Count(owner.all(), "say") > 12 {
		t.Errorf("%d refused", failed)
	}
	me.dial(t, server) // doesn't start it over
	for range 60 {
		me.send(map[string]any{"do": "ping"})
	}
	me.gone(t)
}

func TestDoor(t *testing.T) {
	door, now := newDoor(), time.Now()
	for range strikesMax {
		if !door.enter("a", now) {
			t.Fatal("blocked too soon")
		}
		door.leave("a")
		door.failed("a", now)
	}
	if door.enter("a", now) || !door.enter("b", now) {
		t.Error("blocked the wrong one")
	}
	if !door.enter("a", now.Add(strikesFor+time.Second)) {
		t.Error("blocked for good")
	}
	for range strangersEach {
		door.enter("c", now)
	}
	if door.enter("c", now) {
		t.Error("too many from one address")
	}
	for index := range 2 * doorMax {
		door.failed(string(rune(index+500)), now)
	}
	if len(door.strikes) > doorMax {
		t.Error("remembers without end")
	}
}

func TestBlocksAfterFailures(t *testing.T) {
	server, _, _ := started(t)
	me := paired(t, server)
	for range strikesMax {
		refused(server, newPhone(t).config())
	}
	eventually(t, "blocked", func() bool { return refused(server, me.config()) })
}

// TestIdleStrangers leaves room again after connections that never say anything.
func TestIdleStrangers(t *testing.T) {
	server, _, _ := started(t)
	var idle []net.Conn
	for range strangersMax {
		conn, err := net.Dial("tcp", server.Status().Address)
		if err != nil {
			t.Fatal(err)
		}
		idle = append(idle, conn)
	}
	eventually(t, "full", func() bool {
		server.door.mu.Lock()
		defer server.door.mu.Unlock()
		return server.door.trying["127.0.0.1"] == strangersEach
	})
	for _, conn := range idle {
		conn.Close()
	}
	eventually(t, "free again", func() bool {
		server.door.mu.Lock()
		defer server.door.mu.Unlock()
		return len(server.door.trying) == 0
	})
	paired(t, server)
}

// MARK: Where it listens

func TestAddresses(t *testing.T) {
	at := netip.MustParseAddr
	have := []place{{at("192.168.1.5"), false}, {at("100.70.0.1"), false}, {at("100.80.0.2"), true}, {at("127.0.0.1"), false}, {at("8.8.8.8"), false}}
	if got, err := listenOn("", have); err != nil || got != at("100.80.0.2") {
		t.Errorf("Tailscale's: %v, %v", got, err)
	}
	if _, err := listenOn("", have[:2]); !errors.Is(err, errNoNetwork) {
		t.Errorf("listened without Tailscale: %v", err)
	}
	if got, err := listenOn("192.168.1.5", have); err != nil || got != at("192.168.1.5") {
		t.Errorf("chosen: %v, %v", got, err)
	}
	if _, err := listenOn("10.0.0.1", have); err == nil {
		t.Error("listened on an address this Mac doesn't have")
	}
	for _, text := range []string{"0.0.0.0", "::", "8.8.8.8", "::ffff:8.8.8.8", "2001:db8::1", "169.254.1.1", "224.0.0.1", "example.com", ""} {
		if _, err := ParseListen(text); err == nil {
			t.Errorf("would listen on %q", text)
		}
	}
	for _, one := range []struct {
		on, from string
		want     bool
	}{
		{"100.80.0.2", "100.90.0.1", true}, {"100.80.0.2", "192.168.1.9", false}, {"100.80.0.2", "8.8.8.8", false},
		{"192.168.1.5", "192.168.1.9", true}, {"192.168.1.5", "8.8.8.8", false},
		{"127.0.0.1", "127.0.0.1", true}, {"127.0.0.1", "192.168.1.9", false},
	} {
		if near(at(one.on), at(one.from)) != one.want {
			t.Errorf("%+v", one)
		}
	}
}

func TestNames(t *testing.T) {
	for name, want := range map[string]string{
		" Pixel\n9 ": "Pixel 9", "": "Phone", "\u202e\x1b[31m": "[31m", "a” control this Mac? Click “b": "a control this Mac? Click b",
		strings.Repeat("x", 100): strings.Repeat("x", nameMax) + "…",
	} {
		if got := clean(name, "Phone"); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func FuzzRequest(f *testing.F) {
	f.Add([]byte(`{"seq":1,"do":"say","id":"1","text":"x"}`))
	f.Add([]byte(`{"seq":-1}`))
	f.Fuzz(func(t *testing.T, line []byte) {
		if got, err := parseRequest(line); err == nil && !json.Valid(line) {
			t.Errorf("took %q as %+v", line, got)
		}
		clean(string(line), "x")
		readLine(bufio.NewReader(strings.NewReader(string(line))), 16)
		if _, err := parseApprover(line); err == nil {
			t.Skip()
		}
	})
}
