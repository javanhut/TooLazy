package remote

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
)

// Owner is the TooLazy that phones control. Its methods may be called at any time, and
// only StopAway has to return quickly.
type Owner interface {
	// Say gives a task, or adds to the phone's task that's running.
	Say(text string)
	Stop()
	Pause()
	Resume()
	// StopAway ends what phones asked for, and nothing else.
	StopAway()
	// Look is a JPEG of the screen.
	Look() ([]byte, error)
	Locked() bool
	// Confirm asks the person at the Mac. Only a click there counts.
	Confirm(title, detail string) bool
	// Tell shows the person at the Mac something short.
	Tell(text string)
	// Listening is told when remote access starts and ends.
	Listening(on bool)
}

const (
	handshakeTime = 10 * time.Second
	// silenceMax is how long a phone may be silent. It says something every 25 seconds.
	silenceMax = 75 * time.Second
	writeTime  = 20 * time.Second
	// confirmTime is a little more than a question at the Mac stays up.
	confirmTime = time.Minute
	pairingTime = 2 * time.Minute
	devicesMax  = 5
	// forgetAfter is when a phone that's never used has to be paired again.
	forgetAfter = 60 * 24 * time.Hour
	messagesMax = 50
	messageMax  = 8000 // characters
	saidMax     = 256
	outMax      = 128
)

// Server is the Mac's side of remote access.
type Server struct {
	vault  Vault
	owner  Owner
	door   *door
	places func() []place // the Mac's networks, which tests may change
	port   int
	name   string

	// telling is held while the owner is told whether it's on, so that the last word is right.
	telling sync.Mutex
	// saving is held while writing to the vault, which macOS may hold up.
	saving sync.Mutex

	mu   sync.Mutex
	kept record
	// broken is why the vault can't be used, or nil.
	broken error
	// written is when each phone was last seen according to the vault, by its ID.
	written map[string]time.Time
	cert    tls.Certificate
	id      string
	// stop is closed to end listening. It's nil while remote access is off.
	stop     chan struct{}
	listener net.Listener
	problem  string
	open     map[net.Conn]bool
	clients  map[string]*client // by the phone's ID
	allowed  map[string]*allowance
	pairing  *pairing

	session   string
	number    uint64
	messages  []message
	said      []string // tasks that arrived, so that none runs twice
	state     State
	questions map[string]*Question
}

// pairing is an invitation that's open.
type pairing struct {
	secret string
	until  time.Time
}

// New prepares remote access on a port. Nothing listens until Start or TurnOn.
func New(vault Vault, owner Owner, port int) *Server {
	name, _ := os.Hostname()
	return &Server{vault: vault, owner: owner, door: newDoor(), places: places, port: port, name: clean(name, "Mac"),
		open: map[net.Conn]bool{}, clients: map[string]*client{}, allowed: map[string]*allowance{},
		written: map[string]time.Time{},
		session: random(8), questions: map[string]*Question{}}
}

// Start goes on as the last time: off, unless the person had turned it on.
func (s *Server) Start() {
	kept, err := load(s.vault)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken = err; err != nil {
		notice.Logf("Remote access is off: %v.", err)
		return
	}
	s.kept = kept
	s.kept.Devices = slices.DeleteFunc(s.kept.Devices, stale)
	if kept.On {
		if err := s.begin(); err != nil {
			s.broken = err
			notice.Logf("Remote access is off: %v.", err)
		}
	}
}

func stale(one device) bool { return time.Since(one.Seen) > forgetAfter }

// begin starts listening. The caller holds the lock.
func (s *Server) begin() (err error) {
	if s.stop != nil {
		return nil
	}
	if s.cert, s.id, err = certificate(s.kept.Key); err != nil {
		return err
	}
	s.stop = make(chan struct{})
	go s.listening()
	go s.listen(s.stop, s.config(), s.kept.Listen)
	return nil
}

// end stops everything at once. The caller holds the lock.
func (s *Server) end() {
	if s.stop == nil {
		return
	}
	close(s.stop)
	s.stop, s.pairing, s.problem, s.messages = nil, nil, "", nil
	if s.listener != nil {
		s.listener.Close()
		s.listener = nil
	}
	for _, one := range s.clients {
		one.finish()
		delete(s.open, one.conn)
	}
	clear(s.clients)
	for conn := range s.open {
		conn.Close()
	}
	clear(s.open)
	go s.listening()
}

func (s *Server) listening() {
	s.telling.Lock()
	defer s.telling.Unlock()
	s.mu.Lock()
	on := s.stop != nil
	s.mu.Unlock()
	s.owner.Listening(on)
}

// save keeps the record as it is by now, so a slow write never brings back an older one.
func (s *Server) save() error {
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	kept := s.kept.copied()
	s.mu.Unlock()
	if err := kept.save(s.vault); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.written)
	for _, one := range kept.Devices {
		s.written[one.ID] = one.Seen
	}
	return nil
}

var errDeclined = errors.New("nobody allowed that at the Mac")

// TurnOn starts remote access once the person at the Mac clicks Allow. listen is an
// address to use instead of Tailscale's, or "".
func (s *Server) TurnOn(listen string) error {
	if listen != "" {
		address, err := ParseListen(listen)
		if err != nil {
			return err
		}
		listen = address.String()
	}
	s.mu.Lock()
	broken, already := s.broken, s.stop != nil && s.kept.Listen == listen
	s.mu.Unlock()
	if broken != nil {
		return broken
	}
	if already {
		return nil
	}
	if !s.owner.Confirm("Turn on remote access?", "Phones you pair can then give TooLazy tasks and see this Mac's screen from anywhere, over "+
		phrase.OrElse(listen, "Tailscale")+". You turn it off in the menu bar, or with: toolazy remote off") {
		return errDeclined
	}
	s.mu.Lock()
	if s.kept.Key == nil {
		key, err := newKey()
		if err != nil {
			s.mu.Unlock()
			return err
		}
		s.kept.Key = key
	}
	s.end()
	s.kept.On, s.kept.Listen = true, listen
	s.mu.Unlock()
	// Kept first: a key that can't be must not be handed out in a code.
	if err := s.save(); err != nil {
		s.mu.Lock()
		s.kept.On = false
		s.mu.Unlock()
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.kept.On {
		return errors.New("it was turned off again meanwhile")
	}
	return s.begin()
}

// TurnOff ends remote access and what phones asked for. That takes no confirmation, and
// works even if it can't be saved.
func (s *Server) TurnOff() error {
	s.mu.Lock()
	was := s.kept.On || s.stop != nil
	s.kept.On = false
	s.end()
	s.mu.Unlock()
	s.owner.StopAway()
	if !was {
		return nil
	}
	notice.Logf("Remote access is off.")
	if err := s.save(); err != nil {
		return errors.New("it's off now, but may be on again the next time TooLazy opens: " + err.Error())
	}
	return nil
}

// Close ends listening for this run only.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end()
}

// Revoke forgets a phone, by its ID or name, and ends its connection and tasks.
func (s *Server) Revoke(which string) error {
	s.mu.Lock()
	var gone []device
	s.kept.Devices = slices.DeleteFunc(s.kept.Devices, func(one device) bool {
		matches := which != "" && (one.ID == which || one.Name == which)
		if matches {
			gone = append(gone, one)
		}
		return matches
	})
	for _, one := range gone {
		if client := s.clients[one.ID]; client != nil {
			client.conn.NetConn().Close() // now, whatever is still being sent
			delete(s.clients, one.ID)
		}
		delete(s.allowed, one.ID)
	}
	s.mu.Unlock()
	if gone == nil {
		return errors.New("there's no paired phone called " + clean(which, "that"))
	}
	s.owner.StopAway()
	for _, one := range gone {
		notice.Logf("Removed the phone %s from remote access.", one.Name)
	}
	if err := s.save(); err != nil {
		return errors.New("it's removed now, but may be back the next time TooLazy opens: " + err.Error())
	}
	return nil
}

// MARK: Listening

func (s *Server) config() *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{s.cert},
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{Protocol},
		// Go checks that the phone has the key of its certificate. Whose key that is
		// gets checked below, instead of by a certificate authority.
		ClientAuth:             tls.RequireAnyClientCert,
		SessionTicketsDisabled: true, // each connection proves it anew
		VerifyConnection:       s.verify,
	}
}

var errStranger = errors.New("not a paired phone")

// verify ends the handshake for anyone but a paired phone, or while pairing.
func (s *Server) verify(state tls.ConnectionState) error {
	if state.NegotiatedProtocol != Protocol || len(state.PeerCertificates) == 0 {
		return errStranger
	}
	cert := state.PeerCertificates[0]
	if _, ok := p256(cert.PublicKey); !ok {
		return errStranger
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.known(fingerprint(cert)) != nil || s.inviting() {
		return nil
	}
	return errStranger
}

// known is the paired phone with this ID, or nil. The caller holds the lock.
func (s *Server) known(id string) *device {
	for index := range s.kept.Devices {
		if one := &s.kept.Devices[index]; one.ID == id && !stale(*one) {
			return one
		}
	}
	return nil
}

// inviting is whether a new phone may introduce itself. The caller holds the lock.
func (s *Server) inviting() bool {
	return s.stop != nil && s.pairing != nil && time.Now().Before(s.pairing.until)
}

// listen keeps a listener on the right address until stop is closed. Networks come and
// go, such as when the Mac wakes up.
func (s *Server) listen(stop chan struct{}, config *tls.Config, chosen string) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	var on netip.Addr
	for {
		address, err := listenOn(chosen, s.places())
		s.mu.Lock()
		if s.stop != stop {
			s.mu.Unlock()
			return
		}
		if s.listener != nil && (err != nil || address != on) {
			s.listener.Close()
			s.listener = nil
		}
		if err == nil && s.listener == nil {
			var listener net.Listener
			listener, err = net.Listen("tcp", net.JoinHostPort(address.String(), strconv.Itoa(s.port)))
			if err == nil {
				s.listener, on = listener, address
				notice.Logf("Remote access is on, at %s.", listener.Addr())
				go s.accept(listener, config, address)
			}
		}
		s.problem = ""
		if err != nil {
			s.problem = err.Error()
		}
		s.mu.Unlock()
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}

func (s *Server) accept(listener net.Listener, config *tls.Config, on netip.Addr) {
	for {
		conn, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond) // such as too many open files
			continue
		}
		from, err := netip.ParseAddrPort(conn.RemoteAddr().String())
		if err != nil || !near(on, from.Addr()) || !s.door.enter(from.Addr().String(), time.Now()) {
			conn.Close()
			continue
		}
		go s.greet(listener, conn, config, from.Addr().String())
	}
}

// greet finds out who connected.
func (s *Server) greet(listener net.Listener, raw net.Conn, config *tls.Config, from string) {
	defer raw.Close()
	left := false
	leave := func() {
		if !left {
			left = true
			s.door.leave(from)
		}
	}
	defer leave()
	s.mu.Lock()
	if s.listener != listener { // it was turned off meanwhile
		s.mu.Unlock()
		return
	}
	conn := tls.Server(raw, config)
	s.open[conn] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.open, conn)
		s.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), handshakeTime)
	defer cancel()
	if err := conn.HandshakeContext(ctx); err != nil {
		var network net.Error
		if !errors.As(err, &network) && !errors.Is(err, io.EOF) && ctx.Err() == nil {
			s.door.failed(from, time.Now()) // and not for a phone that lost its signal
			partWith(raw)
		}
		return
	}
	id := fingerprint(conn.ConnectionState().PeerCertificates[0])
	s.mu.Lock()
	paired := s.known(id) != nil
	s.mu.Unlock()
	if !paired {
		if !s.introduce(conn, id) {
			s.door.failed(from, time.Now())
		}
		return
	}
	s.door.proved(from)
	leave()
	s.attend(conn, id)
}

// partWith hangs up on someone who was refused. Closing at once, with something of theirs
// still unread, would also take back the refusal, and a phone that was removed would keep
// trying.
func partWith(raw net.Conn) {
	if tcp, ok := raw.(*net.TCPConn); ok {
		tcp.CloseWrite()
		tcp.SetReadDeadline(time.Now().Add(time.Second))
		io.CopyN(io.Discard, tcp, requestMax)
	}
}

// MARK: Pairing

// Pair opens an invitation for one phone, once the person at the Mac clicks Allow, and
// returns what its code says. It holds a secret that works once, within two minutes.
func (s *Server) Pair() (link string, err error) {
	s.mu.Lock()
	err, run := s.canPair(), s.stop
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	// Any program can ask for a code, and the AI can read one off the screen.
	if !s.owner.Confirm("Show a code to pair a phone?", "Only allow this if you asked for it just now. Whoever scans the code can ask to control this Mac.") {
		return "", errDeclined
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.canPair(); err != nil {
		return "", err
	}
	if s.stop != run {
		return "", errors.New("remote access was turned off meanwhile")
	}
	s.pairing = &pairing{secret: random(32), until: time.Now().Add(pairingTime)}
	return pairingLink(s.listener.Addr().String(), s.id, s.pairing.secret, s.name), nil
}

// StopPairing ends the invitation, such as when its code is no longer shown. A phone that
// used it already is still asked about.
func (s *Server) StopPairing() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pairing = nil
}

// canPair is why no phone can be paired now, or nil. The caller holds the lock.
func (s *Server) canPair() error {
	switch {
	case s.stop == nil:
		return errors.New("remote access is off. Turn it on first")
	case s.listener == nil:
		return errors.New(phrase.OrElse(s.problem, "remote access is still starting. Try again"))
	case len(s.kept.Devices) >= devicesMax:
		return errors.New("there are " + strconv.Itoa(devicesMax) + " paired phones already. Remove one first")
	}
	return nil
}

// introduce pairs a phone that has the secret, once the person at the Mac agrees. It's
// false if the phone didn't have it.
func (s *Server) introduce(conn *tls.Conn, id string) bool {
	conn.SetDeadline(time.Now().Add(handshakeTime))
	line, err := readLine(bufio.NewReader(conn), introductionMax)
	if err != nil {
		return false
	}
	got, err := parseRequest(line)
	if err != nil || got.Seq != 1 || got.Do != "pair" {
		return false
	}
	secret, ok := s.redeem(got.Secret)
	if !ok {
		write(conn, reply{Type: "failed", Re: 1, Error: "This code is no longer valid. Make a new one at the Mac."})
		return false
	}
	if _, err := parseApprover(got.Approver); err != nil {
		write(conn, reply{Type: "failed", Re: 1, Error: "The phone's approval key can't be used."})
		return true
	}
	name := clean(got.Name, "Phone")
	conn.SetDeadline(time.Now().Add(confirmTime + writeTime))
	s.mu.Lock()
	mac, run := s.id, s.stop
	s.mu.Unlock()
	if !s.owner.Confirm("Let “"+name+"” control this Mac?", "Only allow this if you're pairing your own phone right now, and it shows the number "+
		matching(mac, id, got.Approver, secret)+".\nIt can then give TooLazy tasks, see the screen and approve risky steps from anywhere, until you remove it.") {
		write(conn, reply{Type: "failed", Re: 1, Error: "It wasn't allowed at the Mac."})
		return true
	}
	now := time.Now()
	s.mu.Lock()
	if run == nil || s.stop != run || len(s.kept.Devices) >= devicesMax {
		s.mu.Unlock()
		return true
	}
	s.kept.Devices = append(s.kept.Devices, device{ID: id, Name: s.unused(name), Approver: got.Approver, Paired: now, Seen: now})
	s.mu.Unlock()
	if err := s.save(); err != nil {
		s.mu.Lock()
		s.kept.Devices = slices.DeleteFunc(s.kept.Devices, func(one device) bool { return one.ID == id })
		s.mu.Unlock()
		notice.Logf("Couldn't pair a phone: %v.", err)
		write(conn, reply{Type: "failed", Re: 1, Error: "The Mac couldn't save it in its keychain."})
		return true
	}
	notice.Logf("Paired the phone %s.", name)
	write(conn, reply{Type: "paired", Re: 1})
	return true
}

// redeem uses up the invitation if this is its secret. Guessing 256 bits is hopeless, so a
// wrong one doesn't end it: that would let others on the network keep phones from pairing.
func (s *Server) redeem(secret string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.inviting() || !same(secret, s.pairing.secret) {
		return "", false
	}
	s.pairing = nil
	return secret, true
}

// unused is a name that no other phone has, so that removing one by name is clear. The
// caller holds the lock.
func (s *Server) unused(name string) string {
	taken := func(name string) bool {
		return slices.ContainsFunc(s.kept.Devices, func(one device) bool { return one.Name == name })
	}
	for number, first := 2, name; taken(name); number++ {
		name = first + " " + strconv.Itoa(number)
	}
	return name
}

func random(size int) string {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		panic(err) // there's no safe way to go on without random numbers
	}
	return hex.EncodeToString(data)
}

// MARK: What the person sees

// Status is remote access as the menu bar and the command show it.
type Status struct {
	On bool
	// Address is where it listens, and Problem why it doesn't.
	Address string
	Problem string
	Phones  []Phone
	// Pairing is whether a code is open that a phone could still use.
	Pairing bool
}

// Phone is a paired phone, for the person to read.
type Phone struct {
	ID, Name  string
	Seen      time.Time
	Connected bool
}
