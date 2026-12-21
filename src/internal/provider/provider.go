// Package provider talks to model servers, in the formats they speak.
package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

const OllamaURL = "http://localhost:11434/v1"

const OpenAIURL = "https://api.openai.com/v1"

// SavedToken reads only the credential for this OpenAI-compatible endpoint.
var SavedToken = func(address string) (string, error) { return "", nil }

func TokenAddress(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(base))) {
		return ""
	}
	return strings.TrimSuffix(base, "/")
}

// SavedKey returns the key for Anthropic that the person saved, or "" if there's none.
var SavedKey = func() (string, error) { return "", nil }

// KeyInEnvironment is whether TooLazy was started with a key or sign-in for Claude.
// That comes before a saved key.
func KeyInEnvironment() bool {
	return os.Getenv("TOOLAZY_API_KEY") != "" || os.Getenv("ANTHROPIC_API_KEY") != "" || os.Getenv("ANTHROPIC_AUTH_TOKEN") != ""
}

// New starts a conversation with the model that was chosen. There's no other
// to fall back on: what the screen shows only ever goes where the person said.
func New(kind, baseURL, model, effort string, requests *int) (Provider, error) {
	key := os.Getenv("TOOLAZY_API_KEY")
	if kind != Claude {
		if address := TokenAddress(baseURL); kind == OpenAI && key == "" && address != "" {
			var err error
			if key, err = SavedToken(address); err != nil {
				return nil, notice.Errorf("Could not read the server token from Keychain: %v", err)
			}
		}
		return NewOpenAI(baseURL, model, key, effort, requests), nil
	}
	token := ""
	if key == "" && IsAnthropic(baseURL) { // keys for Anthropic go nowhere else
		key, token = os.Getenv("ANTHROPIC_API_KEY"), os.Getenv("ANTHROPIC_AUTH_TOKEN")
		if key == "" && token == "" {
			var err error
			if key, err = SavedKey(); err != nil {
				return nil, notice.Errorf("Couldn't read the Claude API key from your keychain: %v", err)
			}
		}
		if key == "" && token == "" {
			return nil, notice.Errorf("Claude needs you to sign in. Save an API key with \"Claude API Key\" in the TooLazy Menu Bar app.\n" +
				"Or in a terminal, with Anthropic's command line tool: `ant auth login`, then\n" +
				"  export ANTHROPIC_AUTH_TOKEN=$(ant auth print-credentials --access-token)\n" +
				"Or set ANTHROPIC_API_KEY to an API key. Both are for a Claude Console account, which is separate from claude.ai.")
		}
	}
	return NewClaude(baseURL, model, key, token, effort, requests), nil
}

// Provider is one conversation with a model, in the format its server speaks.
type Provider interface {
	// Say adds something the person said.
	Say(text string)
	// Answer adds the results of the latest reply's tool calls, in their order.
	Answer(results []tool.Result)
	// Reply asks for the model's next turn and adds it to the conversation. heard
	// gets the text as it arrives. After an error, nothing has been added.
	Reply(ctx context.Context, heard func(text string)) (Turn, error)
	// Cut adds as much of an interrupted reply as the person got to hear.
	Cut(said string)
	// Think sets how hard the model thinks from the next reply on. "" leaves it to
	// the server.
	Think(effort string)
}

// Turn is what a model said and wants done.
type Turn struct {
	Text  string
	Calls []ToolCall
}

// errTruncated is for a reply that stops at a length limit. Without a tool call it
// would look like the final answer, and the task as if it were finished.
var errTruncated = notice.Errorf("The model ran out of room before the end of its reply, so the task may not be finished. " +
	"Give the model a larger context (num_ctx in Ollama), or try a smaller task.")

type ToolCall struct {
	ID, Name  string
	Arguments any
}

const (
	OpenAI = "openai"
	Claude = "claude"

	ClaudeURL   = "https://api.anthropic.com"
	ClaudeModel = "claude-opus-5-5"
)

// remote is a model server.
type remote struct {
	url    string
	header http.Header
	client *http.Client
	// calls counts requests, retries included.
	calls *int
	// backoff is the wait before the first retry.
	backoff time.Duration
}

func newRemote(address string, calls *int) remote {
	// No limit on the whole reply, which may take minutes, but one on how long a
	// server may say nothing at all.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 5 * time.Minute
	// A redirect could take the screen, and the key, to another server.
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return remote{address, http.Header{"Content-Type": {"application/json"}}, client, calls, time.Second}
}

// post sends a request and returns a successful response, retrying the transient
// failures. The caller closes its body.
func (r remote) post(ctx context.Context, request map[string]any) (*http.Response, error) {
	body, err := wire.Encode(request)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		*r.calls++
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		request.Header = r.header
		response, err := r.client.Do(request)
		if err != nil {
			var network *net.OpError
			if ctx.Err() == nil && errors.As(err, &network) && network.Op == "dial" {
				return nil, &unreachable{request.URL.Host, network.Err}
			}
			return nil, err
		}
		if response.StatusCode == http.StatusOK {
			return response, nil
		}
		data, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		response.Body.Close()
		status := response.StatusCode
		if attempt >= 3 || (status != http.StatusTooManyRequests && status < 500) {
			detail := string(data)
			for _, secret := range []string{strings.TrimPrefix(r.header.Get("Authorization"), "Bearer "), r.header.Get("X-Api-Key")} {
				if secret != "" {
					detail = strings.ReplaceAll(detail, secret, "[hidden]")
				}
			}
			return nil, notice.Errorf("The model server returned HTTP %d: %s", status, phrase.Clipped(detail, 500))
		}
		select {
		case <-time.After(r.backoff << attempt):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// unreachable is the error for a server that can't be connected to at all.
type unreachable struct {
	host  string
	cause error
}

func (u *unreachable) Error() string {
	return "Couldn't connect to the model server at " + u.host + " (" + u.cause.Error() + "). " +
		"Check the address, and that the server is running. Ollama starts with its app, or with `ollama serve`."
}

// readEvents reads server-sent events and gives the data of each to handle,
// until that says it's done. A stream that ends before then was cut off.
func readEvents(body io.Reader, handle func(data map[string]any) (done bool, err error)) error {
	reader := bufio.NewReader(body)
	var data []byte
	for {
		line, err := reader.ReadBytes('\n')
		line = bytes.TrimRight(line, "\r\n")
		if value, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, bytes.TrimPrefix(value, []byte(" "))...)
		}
		if (len(line) == 0 || err != nil) && len(data) > 0 {
			if string(data) == "[DONE]" {
				return nil
			}
			parsed, decodeErr := wire.Decode(data)
			event, ok := parsed.(map[string]any)
			if decodeErr != nil || !ok {
				return notice.Errorf("The model server's reply wasn't in the expected format: %s", phrase.Clipped(string(data), 500))
			}
			if done, err := handle(event); err != nil || done {
				return err
			}
			data = data[:0]
		}
		if errors.Is(err, io.EOF) {
			return notice.Errorf("The model server's reply broke off.")
		}
		if err != nil {
			return err
		}
	}
}

// ParseArguments accepts an object, a JSON string holding one, or nothing at
// all. Anything else is malformed.
func ParseArguments(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case nil:
		return map[string]any{}, true
	case map[string]any:
		return typed, true
	case string:
		if typed == "" {
			return map[string]any{}, true
		}
		parsed, err := wire.Decode([]byte(typed))
		if err != nil {
			return nil, false
		}
		object, ok := parsed.(map[string]any)
		return object, ok
	default:
		return nil, false
	}
}

// MARK: Where a model runs

// Locality is where what the model is told ends up.
type Locality int

const (
	Elsewhere Locality = iota // it leaves this Mac
	Unproven                  // the server is on this Mac, but may pass it on
	OnThisMac
)

// Residence describes where a model runs, for the person to read.
type Residence struct {
	Locality Locality
	Text     string
	// Abilities is what the server says the model can do, if it says.
	Abilities []string
	// Grid is whether the model is of a family that gives positions from 0 to
	// 1000, whatever size the picture is. False if the server doesn't say.
	Grid bool
	// Down is why the server couldn't be asked, if nothing answers there.
	Down error
}

// isLoopback is whether an address is this Mac, by name or number. A name that
// merely resolves to it doesn't count, because that can change.
func isLoopback(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

// ResidenceOf finds out where a model runs. An Ollama server on this Mac also
// offers models that run in its cloud, so the address alone proves nothing.
func ResidenceOf(ctx context.Context, base, model string) Residence {
	parsed, err := url.Parse(base)
	if err != nil || !isLoopback(base) {
		host := base
		if err == nil {
			host = parsed.Host
		}
		return Residence{Locality: Elsewhere, Text: model + " runs at " + host + ": what it sees and hears leaves this Mac"}
	}
	about, err := showModel(ctx, base, model)
	if down := (*unreachable)(nil); errors.As(err, &down) {
		return Residence{Locality: Unproven, Text: down.Error(), Down: down}
	}
	if err != nil {
		if abilities, ok := askLlama(ctx, base); ok {
			return Residence{Locality: OnThisMac, Text: model + " runs on this Mac, in llama.cpp", Abilities: abilities}
		}
		return Residence{Locality: Unproven, Text: model + " is served by " + parsed.Host + " on this Mac, which didn't say whether it runs here or passes everything on"}
	}
	if about.RemoteHost != "" || about.RemoteModel != "" {
		return Residence{Locality: Elsewhere, Text: model + " is only passed on by this Mac's Ollama: what it sees and hears goes to " + phrase.OrElse(about.RemoteHost, "another server"), Abilities: about.Capabilities, Grid: onGrid(about.Details.Family)}
	}
	return Residence{Locality: OnThisMac, Text: model + " runs on this Mac", Abilities: about.Capabilities, Grid: onGrid(about.Details.Family)}
}

// ollamaModel is what Ollama says about a model.
type ollamaModel struct {
	RemoteHost   string   `json:"remote_host"`
	RemoteModel  string   `json:"remote_model"`
	Capabilities []string `json:"capabilities"`
	Details      struct {
		Format string `json:"format"`
		Family string `json:"family"` // what it's built on, whatever it's called
	} `json:"details"`
}

// onGrid is whether models of a family give positions from 0 to 1000. Qwen's do
// from version 3 on; 2.5 gave pixels.
func onGrid(family string) bool {
	return strings.HasPrefix(family, "qwen3")
}

// showModel asks an Ollama server about one of its models.
func showModel(ctx context.Context, base, model string) (ollamaModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	calls := 0
	server := newRemote(serverRoot(base)+"/api/show", &calls)
	server.backoff = 100 * time.Millisecond
	response, err := server.post(ctx, map[string]any{"model": model})
	if err != nil {
		return ollamaModel{}, err
	}
	defer response.Body.Close()
	var about ollamaModel
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<20)).Decode(&about); err != nil {
		return ollamaModel{}, err
	}
	// Ollama names its cloud models like this, and doesn't always say where they run.
	if about.RemoteHost == "" && (strings.HasSuffix(model, ":cloud") || strings.HasSuffix(model, "-cloud")) {
		about.RemoteHost = "Ollama's cloud"
	}
	if about.Details.Format == "" && about.RemoteHost == "" && about.RemoteModel == "" {
		return ollamaModel{}, notice.Errorf("%s didn't describe %s", base, model)
	}
	return about, nil
}

// askLlama asks a llama.cpp server what its model can do. ok is false if it's
// something else. Such a server runs its model itself.
func askLlama(ctx context.Context, base string) (abilities []string, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, serverRoot(base)+"/props", nil)
	if err != nil {
		return nil, false
	}
	calls := 0
	response, err := newRemote("", &calls).client.Do(request)
	if err != nil {
		return nil, false
	}
	defer response.Body.Close()
	var about struct {
		ModelPath  string `json:"model_path"`
		Build      string `json:"build_info"`
		Modalities struct {
			Vision bool `json:"vision"`
		} `json:"modalities"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 16<<20)).Decode(&about) != nil ||
		about.ModelPath == "" || about.Build == "" {
		return nil, false
	}
	// It doesn't say whether tools work, so we find out when the model uses one.
	abilities = []string{"completion", "tools"}
	if about.Modalities.Vision {
		abilities = append(abilities, "vision")
	}
	return abilities, true
}

// Suits checks a model's abilities against what we need, as far as they're known.
// images is whether it can be sent pictures.
func (r Residence) Suits(model string) (images bool, err error) {
	if r.Abilities == nil {
		return true, nil
	}
	if !slices.Contains(r.Abilities, "tools") {
		return false, notice.Errorf("%s can't call tools, so it can't use this Mac. Choose a model whose server lists \"tools\" among its abilities.", model)
	}
	return slices.Contains(r.Abilities, "vision"), nil
}

// serverRoot is the address of a server without the path of an API.
func serverRoot(base string) string {
	parsed, err := url.Parse(base)
	if err != nil {
		return base
	}
	return parsed.Scheme + "://" + parsed.Host
}
