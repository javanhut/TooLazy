// Package control lets the person's other programs, such as the menu bar app, see
// and change the settings of a running TooLazy.
//
// Each TooLazy listens on a Unix socket of its own, in a folder that only the
// person's account can open. A connection carries one request and one response, each
// a line of JSON. There's no way to give tasks or to answer approvals here. Turning on
// access from a phone, and pairing one, also take a click on the screen.
package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"toolazy/src/internal/wire"
)

// Settings is everything that can change while TooLazy runs.
type Settings struct {
	PermissionMode string `json:"permission_mode"`
	Provider       string `json:"provider"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	// Local refuses models that don't provably run on this Mac.
	Local bool `json:"local"`
	// Effort is how hard the model thinks. "" leaves it to TooLazy.
	Effort   string `json:"effort"`
	MaxTurns int    `json:"max_turns"`
	Images   bool   `json:"images"`
	Grid     bool   `json:"grid"`
	// Apps, if not empty, are the only ones the AI can see and use.
	Apps []string `json:"apps"`
	// Display is counted from 1. 0 means the main one.
	Display    int  `json:"display"`
	Speak      bool `json:"speak"`
	Widget     bool `json:"widget"`
	Microphone bool `json:"microphone"`
}

// Mode is what a TooLazy is running for, which decides what can be set.
type Mode string

const (
	Run    Mode = "run"    // with a model of its own
	Direct Mode = "direct" // plain commands, without a model
	MCP    Mode = "mcp"    // for another AI app
)

// State is what a TooLazy is doing, and its settings.
type State struct {
	OpenAIToken KeySource `json:"openai_token,omitempty"`
	ServerToken KeySource `json:"server_token,omitempty"`
	PID         int       `json:"pid"`
	Mode        Mode      `json:"mode"`
	Opened      bool      `json:"opened"` // as an app, so changes are remembered
	Activity    string    `json:"activity"`
	Paused      bool      `json:"paused"`
	// Waiting is whether changes wait for the current task to end.
	Waiting bool `json:"waiting"`
	// Where says where the model runs, for the person to read.
	Where    string   `json:"where"`
	Settings Settings `json:"settings"`
	// Sees and OnGrid are what became of Images and Grid with this model.
	Sees     bool     `json:"sees"`
	OnGrid   bool     `json:"on_grid"`
	Displays []string `json:"displays"`
	// Key is where the key for Claude comes from, if this TooLazy can use one. The key
	// itself is never told.
	Key KeySource `json:"key,omitempty"`
	// Camera is whether control by hand is on, or "" if this TooLazy doesn't have it.
	// It isn't one of the Settings, because those are remembered, and the camera is
	// always off until the person asks for it.
	Camera Switch `json:"camera,omitempty"`
	// Remote is access from the person's phone, or nil if this TooLazy doesn't have it.
	Remote *Remote `json:"remote,omitempty"`
}

// Remote is access from the person's phone.
type Remote struct {
	On bool `json:"on"`
	// Address is where it listens, and Problem why it doesn't.
	Address string  `json:"address,omitempty"`
	Problem string  `json:"problem,omitempty"`
	Phones  []Phone `json:"phones"`
	// Pairing is whether a phone could use the code that was made last.
	Pairing bool `json:"pairing"`
}

// Phone is a paired phone.
type Phone struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Seen      time.Time `json:"seen"`
	Connected bool      `json:"connected"`
}

// RemoteChange is something to do about remote access. Turning it on and pairing a phone
// also take a click on the screen, because any program could ask for them here.
type RemoteChange struct {
	// Do is on, off, pair, unpair or remove. unpair ends the code that pair gave.
	Do string `json:"do"`
	// Listen is a private address to use instead of Tailscale's, with on.
	Listen string `json:"listen,omitempty"`
	// Phone is the ID or name of the one to remove.
	Phone string `json:"phone,omitempty"`
}

// Switch is something that's on or off.
type Switch string

const (
	On  Switch = "on"
	Off Switch = "off"
)

// KeySource is where the key for Claude comes from.
type KeySource string

const (
	NoKey          KeySource = "none"
	SavedKey       KeySource = "saved"
	EnvironmentKey KeySource = "environment" // which comes before a saved one
)

// Server is a model server to list the models of.
type Server struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Local    bool   `json:"local"`
}

// TokenChange is write-only. An explicit empty value removes a token.
type TokenChange struct {
	BaseURL string  `json:"base_url"`
	Value   *string `json:"value"`
}

// Request asks for one of these things. An empty one only asks for the state.
type Request struct {
	Token *TokenChange `json:"token,omitempty"`
	// Set holds the Settings to change, and leaves out the rest.
	Set json.RawMessage `json:"set,omitempty"`
	// Do is pause, resume, stop, camera_on, camera_off or quit.
	Do     string  `json:"do,omitempty"`
	Models *Server `json:"models,omitempty"`
	// Key is a key for Claude to save. "" removes the one that's saved.
	Key    *string       `json:"key,omitempty"`
	Remote *RemoteChange `json:"remote,omitempty"`
}

// Response has the state after the request, also if that failed.
type Response struct {
	State  State    `json:"state"`
	Models []string `json:"models,omitempty"`
	// Link is what a phone scans to be paired.
	Link  string `json:"link,omitempty"`
	Error string `json:"error,omitempty"`
}

// Owner is the TooLazy that's controlled. Its methods may be called at any time.
type Owner interface {
	State() State
	Set(change json.RawMessage) error
	Do(action string) error
	Models(ctx context.Context, server Server) ([]string, error)
	SaveKey(ctx context.Context, key string) error
	SaveToken(base, value string) error
	Remote(change RemoteChange) (link string, err error)
}

// Merge returns settings with a change applied to them.
func Merge(settings Settings, change json.RawMessage) (Settings, error) {
	settings.Apps = append([]string(nil), settings.Apps...) // or decoding would write into the original
	decoder := json.NewDecoder(strings.NewReader(string(change)))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&settings)
	return settings, err
}

const (
	suffix = ".sock"
	// requestMax is far more than any request needs.
	requestMax = 64 << 10
	patience   = 5 * time.Second
)

// Listen answers requests until close is called.
func Listen(folder string, owner Owner) (close func(), err error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	// It may have been there already, with other permissions.
	if err := os.Chmod(folder, 0o700); err != nil {
		return nil, err
	}
	sweep(folder)
	listener, err := net.Listen("unix", filepath.Join(folder, strconv.Itoa(os.Getpid())+suffix))
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			connection, err := listener.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err != nil {
				time.Sleep(100 * time.Millisecond) // such as too many open files
				continue
			}
			go serve(connection, owner)
		}
	}()
	return func() { listener.Close() }, nil // which removes the file too
}

// Ask sends a request to the TooLazy behind a socket.
func Ask(path string, request Request, patience time.Duration) (response Response, err error) {
	connection, err := net.DialTimeout("unix", path, patience)
	if err != nil {
		return response, err
	}
	defer connection.Close()
	connection.SetDeadline(time.Now().Add(patience))
	data, err := wire.Encode(request)
	if err != nil {
		return response, err
	}
	if _, err := connection.Write(append(data, '\n')); err != nil {
		return response, err
	}
	if err := json.NewDecoder(connection).Decode(&response); err != nil {
		return response, err
	}
	if response.Error != "" {
		return response, errors.New(response.Error)
	}
	return response, nil
}

// Sockets are those of every TooLazy that runs, or did.
func Sockets(folder string) []string {
	paths, _ := filepath.Glob(filepath.Join(folder, "*"+suffix))
	return paths
}

// sweep removes the sockets of processes that are gone, and one left by an earlier
// process with our number.
func sweep(folder string) {
	paths, _ := filepath.Glob(filepath.Join(folder, "*"+suffix))
	for _, path := range paths {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(path), suffix))
		if err == nil && pid > 0 && (pid == os.Getpid() || errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)) {
			os.Remove(path)
		}
	}
}

func serve(connection net.Conn, owner Owner) {
	defer connection.Close()
	connection.SetReadDeadline(time.Now().Add(patience))
	line, err := bufio.NewReader(io.LimitReader(connection, requestMax)).ReadBytes('\n')
	if err != nil {
		return
	}
	data, err := wire.Encode(answer(line, owner))
	if err != nil {
		return
	}
	connection.SetWriteDeadline(time.Now().Add(patience))
	connection.Write(append(data, '\n'))
}

func answer(line []byte, owner Owner) (response Response) {
	var request Request
	err := json.Unmarshal(line, &request)
	switch {
	case err != nil:
	case request.Set != nil:
		err = owner.Set(request.Set)
	case request.Do != "":
		err = owner.Do(request.Do)
	case request.Models != nil:
		response.Models, err = owner.Models(context.Background(), *request.Models)
	case request.Token != nil:
		if request.Token.Value == nil {
			response.Error = "Missing token value."
		} else {
			err = owner.SaveToken(request.Token.BaseURL, *request.Token.Value)
		}
	case request.Key != nil:
		err = owner.SaveKey(context.Background(), *request.Key)
	case request.Remote != nil:
		response.Link, err = owner.Remote(*request.Remote)
	}
	if err != nil {
		response.Error = err.Error()
	}
	response.State = owner.State()
	return response
}
