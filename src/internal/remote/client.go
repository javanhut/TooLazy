package remote

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/tls"
	"net"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/wire"
)

// client is a paired phone that's connected.
type client struct {
	conn   *tls.Conn
	device device
	out    chan reply
	// ending is closed to send what's queued and hang up.
	ending chan struct{}
	once   sync.Once
	// looking is whether a picture is being made for it.
	looking atomic.Bool
}

// send queues a line. A phone that doesn't keep up is cut off, and gets what it missed
// when it's back.
func (c *client) send(line reply) {
	select {
	case c.out <- line:
	default:
		c.conn.NetConn().Close()
	}
}

// finish ends the connection after what's queued. Nothing more is read.
func (c *client) finish() {
	c.once.Do(func() {
		close(c.ending)
		c.conn.SetReadDeadline(time.Now())
	})
}

func (c *client) ended() bool {
	select {
	case <-c.ending:
		return true
	default:
		return false
	}
}

func (c *client) write() {
	defer c.conn.Close()
	for {
		select {
		case line := <-c.out:
			if write(c.conn, line) != nil {
				c.conn.NetConn().Close()
				return
			}
			continue
		default:
		}
		select {
		case line := <-c.out:
			if write(c.conn, line) != nil {
				c.conn.NetConn().Close()
				return
			}
		case <-c.ending:
			if len(c.out) == 0 {
				return
			}
		}
	}
}

func write(conn net.Conn, line reply) error {
	data, err := wire.Encode(line)
	if err != nil {
		return err
	}
	conn.SetWriteDeadline(time.Now().Add(writeTime))
	_, err = conn.Write(append(data, '\n'))
	return err
}

// attend serves a paired phone until it leaves. A phone has one connection: a new one
// replaces the last, which may be from a network it has left.
func (s *Server) attend(conn *tls.Conn, id string) {
	conn.SetDeadline(time.Time{})
	s.mu.Lock()
	known := s.known(id)
	if known == nil || s.stop == nil { // meanwhile
		s.mu.Unlock()
		return
	}
	known.Seen = time.Now()
	// Not compared with the last connection: one that's often back would never be saved.
	news := known.Seen.Sub(s.written[id]) > time.Hour
	me := &client{conn: conn, device: *known, out: make(chan reply, outMax), ending: make(chan struct{})}
	before := s.clients[id]
	if before != nil {
		before.conn.NetConn().Close()
	}
	s.clients[id] = me
	// Its writer closes it from now on, so that ending can still say goodbye.
	delete(s.open, net.Conn(conn))
	may := s.allowed[id]
	if may == nil {
		may = newAllowance()
		s.allowed[id] = may
	}
	s.mu.Unlock()
	if before == nil {
		notice.Logf("The phone %s connected.", me.device.Name)
		s.owner.Tell(me.device.Name + " is connected.")
	}
	if news {
		go s.save()
	}

	written := make(chan struct{})
	go func() { me.write(); close(written) }()
	s.read(me, may)
	me.finish()
	<-written
	s.mu.Lock()
	if s.clients[id] == me {
		delete(s.clients, id)
		notice.Logf("The phone %s left.", me.device.Name)
	}
	s.mu.Unlock()
}

func (s *Server) read(me *client, may *allowance) {
	reader := bufio.NewReader(me.conn)
	for expected := uint64(1); ; expected++ {
		if !me.ended() {
			me.conn.SetReadDeadline(time.Now().Add(silenceMax))
		}
		line, err := readLine(reader, requestMax)
		// Removing a phone also ends what it had sent already.
		if err != nil || me.ended() || !s.serving(me) {
			return
		}
		got, err := parseRequest(line)
		if err != nil || got.Seq != expected || !s.allow(may.messages) {
			return // it isn't our app, or something is very wrong with it
		}
		s.handle(me, may, got)
	}
}

// serving is whether this is still the connection of a paired phone.
func (s *Server) serving(me *client) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clients[me.device.ID] == me
}

func (s *Server) allow(which *bucket) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return which.take(time.Now())
}

// handle carries out one request. This is all that a phone can do. It can't change
// settings, keys or models, turn on the microphone or camera, or pair others.
func (s *Server) handle(me *client, may *allowance, got request) {
	done := func() { me.send(reply{Type: "done", Re: got.Seq}) }
	failed := func(why string) { me.send(reply{Type: "failed", Re: got.Seq, Error: why}) }
	switch got.Do {
	case "ping":
		s.lockedNow()
		done()
	case "hello":
		s.lockedNow()
		s.welcome(me, got)
	case "say":
		text := got.Text
		if got.ID == "" || len(got.ID) > 64 || text == "" || utf8.RuneCountInString(text) > taskMax {
			failed("A task needs 1 to 4000 characters.")
			return
		}
		if !s.first(me.device.ID + " " + got.ID) {
			done() // it got here before, and only the answer was lost
			return
		}
		if !s.allow(may.tasks) {
			s.forget(me.device.ID + " " + got.ID)
			failed("That's too many tasks at once. Wait a little.")
			return
		}
		s.Message(FromPhone, text)
		s.owner.Say(text)
		if !s.serving(me) {
			// It was removed or turned off just now, perhaps before the task was there to end.
			s.owner.StopAway()
			return
		}
		done()
	case "stop":
		s.owner.Stop()
		done()
	case "pause":
		s.owner.Pause()
		done()
	case "resume":
		s.owner.Resume()
		done()
	case "answer":
		if why := s.answered(me.device, got); why != "" {
			failed(why)
			return
		}
		done()
	case "look":
		if !s.allow(may.looks) || !me.looking.CompareAndSwap(false, true) {
			failed("Wait a moment before looking again.")
			return
		}
		go func() {
			defer me.looking.Store(false)
			picture, err := s.owner.Look()
			if err != nil {
				failed(err.Error())
				return
			}
			me.send(reply{Type: "picture", Re: got.Seq, JPEG: picture})
		}()
	case "off":
		notice.Logf("The phone %s turned off remote access.", me.device.Name)
		done()
		if err := s.TurnOff(); err != nil {
			notice.Logf("Remote access: %v.", err)
		}
		s.owner.Tell(me.device.Name + " turned off remote access.")
	default:
		failed("This Mac doesn't know that request.")
	}
}

// first is whether a task hasn't arrived before, and remembers it.
func (s *Server) first(task string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, before := range s.said {
		if before == task {
			return false
		}
	}
	s.said = append(s.said, task)
	s.said = s.said[max(0, len(s.said)-saidMax):]
	return true
}

func (s *Server) forget(task string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, before := range s.said {
		if before == task {
			s.said = append(s.said[:index:index], s.said[index+1:]...)
			return
		}
	}
}

// welcome sends what the phone missed.
func (s *Server) welcome(me *client, got request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	me.send(reply{Type: "done", Re: got.Seq})
	for index := range s.messages {
		if one := s.messages[index]; got.Session != s.session || one.Number > got.After {
			me.send(reply{Type: "message", Message: &one})
		}
	}
	state := s.state
	me.send(reply{Type: "state", State: &state})
	for _, one := range s.questions {
		if line, open := one.line(); open {
			me.send(line)
		}
	}
}

// MARK: What phones get to know

// tell sends a line to every connected phone. The caller holds the lock.
func (s *Server) tell(line reply) {
	for _, one := range s.clients {
		one.send(line)
	}
}

// Show passes on what TooLazy is doing. It never waits.
func (s *Server) Show(state State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state.Locked = s.state.Locked
	s.state = state
	s.tell(reply{Type: "state", State: &state})
}

func (s *Server) lockedNow() {
	locked := s.owner.Locked()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Locked != locked {
		s.state.Locked = locked
		state := s.state
		s.tell(reply{Type: "state", State: &state})
	}
}

// Message passes on something said. The latest are kept for phones that come later, in
// memory only, and only while remote access is on.
func (s *Server) Message(from From, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil || text == "" {
		return
	}
	s.number++
	one := message{s.session, s.number, from, phrase.Clipped(text, messageMax), time.Now().UTC()}
	s.messages = append(s.messages, one)
	s.messages = s.messages[max(0, len(s.messages)-messagesMax):]
	s.tell(reply{Type: "message", Message: &one})
}

// MARK: Questions

// Question is one that a paired phone may answer as well as the person at the Mac.
type Question struct {
	server        *Server
	id            string
	title, detail string
	until         time.Time

	mu      sync.Mutex
	settled bool
	allow   bool
	closed  bool
}

// Ask puts a question to the connected phones, and to any that connect before it's
// closed. The caller has to close it.
func (s *Server) Ask(title, detail string, within time.Duration) *Question {
	asked := &Question{server: s, id: random(16), title: title, detail: detail, until: time.Now().Add(within)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop == nil {
		asked.closed = true
		return asked
	}
	s.questions[asked.id] = asked
	if line, open := asked.line(); open {
		s.tell(line)
	}
	return asked
}

func (q *Question) line() (reply, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	left := int(time.Until(q.until).Seconds())
	return reply{Type: "question", Question: &questionFor{q.id, q.title, q.detail, left}}, left > 0 && !q.settled && !q.closed
}

// Answered is what a phone said, if one did.
func (q *Question) Answered() (allow, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.allow, q.settled
}

// settle takes the first answer.
func (q *Question) settle(allow bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.settled || q.closed || !time.Now().Before(q.until) {
		return false
	}
	q.settled, q.allow = true, allow
	return true
}

// Close ends the question. An answer after this does nothing.
func (q *Question) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	s := q.server
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.questions[q.id] != nil {
		delete(s.questions, q.id)
		s.tell(reply{Type: "closed", Closed: q.id})
	}
}

// answered takes a phone's answer to a question, and returns what's wrong with it.
// Saying no needs no proof. Saying yes needs a signature by the key that the phone only
// uses after checking that it's the person.
func (s *Server) answered(from device, got request) string {
	s.mu.Lock()
	asked, mac := s.questions[got.Question], s.id
	paired := s.known(from.ID) != nil
	s.mu.Unlock()
	const over = "This question is no longer open."
	if asked == nil || !paired {
		return over
	}
	if got.Allow {
		key, err := parseApprover(from.Approver)
		sum := sha256.Sum256(approval(mac, from.ID, asked.id, asked.title, asked.detail))
		if err != nil || !ecdsa.VerifyASN1(key, sum[:], got.Signature) {
			notice.Logf("The phone %s sent an approval without a valid signature. It was ignored.", from.Name)
			return "The approval wasn't signed by this phone's approval key."
		}
	}
	if !asked.settle(got.Allow) {
		return over
	}
	notice.Logf("The phone %s answered a question: %s.", from.Name, map[bool]string{true: "allowed", false: "declined"}[got.Allow])
	return ""
}

// Status is for the person at the Mac.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := Status{On: s.stop != nil, Problem: s.problem, Pairing: s.inviting()}
	if s.listener != nil {
		now.Address = s.listener.Addr().String()
	}
	if s.broken != nil {
		now.Problem = s.broken.Error()
	}
	for _, one := range s.kept.Devices {
		now.Phones = append(now.Phones, Phone{one.ID, one.Name, one.Seen, s.clients[one.ID] != nil})
	}
	return now
}
