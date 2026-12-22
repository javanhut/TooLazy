package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// What TooLazy says and is asked, as in src/internal/control. That package is
// internal to TooLazy, and this app builds without it.

type settings struct {
	PermissionMode string   `json:"permission_mode"`
	Provider       string   `json:"provider"`
	BaseURL        string   `json:"base_url"`
	Model          string   `json:"model"`
	Local          bool     `json:"local"`
	Effort         string   `json:"effort"`
	MaxTurns       int      `json:"max_turns"`
	Images         bool     `json:"images"`
	Grid           bool     `json:"grid"`
	Apps           []string `json:"apps"`
	Display        int      `json:"display"`
	Speak          bool     `json:"speak"`
	Widget         bool     `json:"widget"`
	Microphone     bool     `json:"microphone"`
}

const (
	modeRun    = "run"    // with a model of its own
	modeDirect = "direct" // plain commands, without a model
	modeMCP    = "mcp"    // for another AI app
)

type state struct {
	OpenAIToken string   `json:"openai_token,omitempty"`
	ServerToken string   `json:"server_token,omitempty"`
	PID         int      `json:"pid"`
	Mode        string   `json:"mode"`
	Opened      bool     `json:"opened"`
	Activity    string   `json:"activity"`
	Paused      bool     `json:"paused"`
	Waiting     bool     `json:"waiting"`
	Where       string   `json:"where"`
	Settings    settings `json:"settings"`
	Sees        bool     `json:"sees"`
	OnGrid      bool     `json:"on_grid"`
	Displays    []string `json:"displays"`
	// Key is where the key for Claude comes from. It's "" if TooLazy has no use for
	// one, or is too old to save it.
	Key string `json:"key"`
	// Camera is "on" or "off". It's "" if TooLazy has no control by hand, or is too
	// old to switch it from here.
	Camera string `json:"camera"`
	// Remote is nil if TooLazy has no remote access, or is too old for it.
	Remote *remote `json:"remote"`

	socket string
}

// remote is access from the person's phone.
type remote struct {
	On      bool    `json:"on"`
	Address string  `json:"address"`
	Problem string  `json:"problem"`
	Phones  []phone `json:"phones"`
	// Pairing is whether a phone could still use the code that's shown.
	Pairing bool `json:"pairing"`
}

type phone struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Seen      time.Time `json:"seen"`
	Connected bool      `json:"connected"`
}

type remoteChange struct {
	Do    string `json:"do"` // on, off, pair, unpair or remove
	Phone string `json:"phone,omitempty"`
}

const (
	keyNone        = "none"
	keySaved       = "saved"
	keyEnvironment = "environment"
)

type server struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Local    bool   `json:"local"`
}

type TokenChange struct {
	BaseURL string  `json:"base_url"`
	Value   *string `json:"value"`
}

type request struct {
	Token  *TokenChange   `json:"token,omitempty"`
	Set    map[string]any `json:"set,omitempty"`
	Do     string         `json:"do,omitempty"`
	Models *server        `json:"models,omitempty"`
	Key    *string        `json:"key,omitempty"` // "" removes it
	Remote *remoteChange  `json:"remote,omitempty"`
}

type response struct {
	State  state    `json:"state"`
	Models []string `json:"models"`
	Link   string   `json:"link"` // for a phone to scan
	Error  string   `json:"error"`
}

const (
	quick = 2 * time.Second // for what TooLazy knows by itself
	slow  = time.Minute     // for what it has to ask a model server
)

// ask sends a request to the TooLazy behind a socket.
func ask(socket string, what request, patience time.Duration) (response, error) {
	var got response
	connection, err := net.DialTimeout("unix", socket, quick)
	if err != nil {
		return got, errors.New("TooLazy isn't running any more.")
	}
	defer connection.Close()
	connection.SetDeadline(time.Now().Add(patience))
	if err := json.NewEncoder(connection).Encode(what); err != nil {
		return got, fmt.Errorf("Couldn't reach TooLazy: %w", err)
	}
	if err := json.NewDecoder(bufio.NewReader(connection)).Decode(&got); err != nil {
		return got, fmt.Errorf("TooLazy didn't answer: %w", err)
	}
	got.State.socket = socket
	if got.Error != "" {
		return got, errors.New(got.Error)
	}
	return got, nil
}

// running finds every TooLazy that answers, the app first.
func running(folder string) []state {
	sockets, _ := filepath.Glob(filepath.Join(folder, "*.sock"))
	found := make([]state, len(sockets))
	var asking sync.WaitGroup
	for index, socket := range sockets {
		asking.Add(1)
		go func() {
			defer asking.Done()
			if got, err := ask(socket, request{}, quick); err == nil {
				found[index] = got.State
			}
		}()
	}
	asking.Wait()
	found = slices.DeleteFunc(found, func(one state) bool { return one.PID == 0 }) // left by one that's gone
	rank := func(one state) int {
		if one.Opened {
			return -1
		}
		return slices.Index([]string{modeRun, modeDirect, modeMCP}, one.Mode)
	}
	slices.SortFunc(found, func(a, b state) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.PID, b.PID))
	})
	return found
}

// supportFolder is where TooLazy keeps its sockets and remembered settings.
func supportFolder() (string, error) {
	folder, err := os.UserConfigDir()
	return filepath.Join(folder, "TooLazy"), err
}
