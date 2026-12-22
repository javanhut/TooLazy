package remote

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// Protocol is agreed on in TLS, so that anything else ends there.
const Protocol = "toolazy-remote/1"

const (
	// requestMax is the longest line a phone may send.
	requestMax = 64 << 10
	// introductionMax is the same before it's paired.
	introductionMax = 4 << 10
	taskMax         = 4000 // characters
	nameMax         = 40
)

// request is a line from the phone. Seq counts from 1 on each connection, without gaps.
type request struct {
	Seq uint64 `json:"seq"`
	// Do is pair, hello, say, stop, pause, resume, answer, look, off or ping.
	Do string `json:"do"`

	// With hello: the last message the phone has, and of which session.
	Session string `json:"session,omitempty"`
	After   uint64 `json:"after,omitempty"`
	// With say. ID is the phone's own, so sending it again does nothing.
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
	// With answer.
	Question  string `json:"question,omitempty"`
	Allow     bool   `json:"allow,omitempty"`
	Signature []byte `json:"signature,omitempty"`
	// With pair.
	Secret   string `json:"secret,omitempty"`
	Name     string `json:"name,omitempty"`
	Approver []byte `json:"approver,omitempty"`
}

// reply is a line to the phone. Type says which of the fields it has.
type reply struct {
	// Type is done, failed, state, message, question, closed, picture or paired.
	Type string `json:"type"`
	// Re is the Seq of the request it answers.
	Re       uint64       `json:"re,omitempty"`
	Error    string       `json:"error,omitempty"`
	State    *State       `json:"state,omitempty"`
	Message  *message     `json:"message,omitempty"`
	Question *questionFor `json:"question,omitempty"`
	Closed   string       `json:"closed,omitempty"`
	JPEG     []byte       `json:"jpeg,omitempty"`
}

// State is what the phone shows about the Mac.
type State struct {
	Activity string   `json:"activity"`
	Task     string   `json:"task"`
	Paused   bool     `json:"paused"`
	Queue    []string `json:"queue"`
	// Locked is whether the Mac's screen is, so that nothing can be done on it.
	Locked bool `json:"locked"`
}

// message is something said, by the person or by TooLazy. Session changes when TooLazy
// starts over, and with it the numbers.
type message struct {
	Session string    `json:"session"`
	Number  uint64    `json:"number"`
	From    From      `json:"from"`
	Text    string    `json:"text"`
	Time    time.Time `json:"time"`
}

// From is who said something.
type From string

const (
	FromPhone   From = "phone"
	FromMac     From = "mac"
	FromTooLazy From = "toolazy"
)

// questionFor is a question as a phone gets it.
type questionFor struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Seconds are left to answer. The clocks of the two may differ.
	Seconds int `json:"seconds"`
}

// approval is what a phone signs to allow something: which Mac, which phone, which
// question, and what it said. A signature is of no use for anything else.
func approval(mac, phone, question, title, detail string) []byte {
	return []byte("toolazy approval v1\n" + mac + "\n" + phone + "\n" + question + "\n" + digest(title, detail) + "\nallow")
}

// digest is of several texts, each with its length, so that none can pass for part of
// another.
func digest(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(part)))
		hash.Write(length[:])
		io.WriteString(hash, part)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// matching is the number that both screens show while pairing.
func matching(mac, phone string, approver []byte, secret string) string {
	sum, _ := hex.DecodeString(digest("toolazy pairing v1", mac, phone, string(approver), secret))
	number := binary.BigEndian.Uint32(sum) % 1_000_000
	return fmt.Sprintf("%03d %03d", number/1000, number%1000)
}

var errTooLong = errors.New("a line is too long")

// readLine reads one line of at most limit bytes. It never holds more than that.
func readLine(reader *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		piece, err := reader.ReadSlice('\n')
		if len(line)+len(piece) > limit {
			return nil, errTooLong
		}
		line = append(line, piece...)
		if err == nil {
			return line, nil
		}
		if err != bufio.ErrBufferFull {
			return nil, err
		}
	}
}

func parseRequest(line []byte) (request, error) {
	var got request
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&got); err != nil {
		return got, errors.New("not a request")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return got, errors.New("more than one request in a line")
	}
	return got, nil
}
