package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"toolazy/src/internal/notice"
)

// Models uses only the selected server. Listing is optional, so a server
// without a catalog still allows manual entry in the picker.
func Models(ctx context.Context, kind, base string, local bool) ([]string, error) {
	if local && !isLoopback(base) {
		return nil, notice.Errorf("--local requires a local model server")
	}
	// Reuse the provider's authentication and redirect policy. No chat
	// messages are sent during discovery.
	chat, err := New(kind, base, "", "", new(int))
	if err != nil {
		return nil, err
	}
	var server remote
	switch c := chat.(type) {
	case *openAIChat:
		server = c.server
		server.url = strings.TrimSuffix(server.url, "/chat/completions") + "/models"
	case *claudeChat:
		server = c.server
		server.url = strings.TrimSuffix(server.url, "/messages") + "/models"
		server.header.Del("Anthropic-Beta")
	default:
		return nil, nil
	}
	models := server.listModels(ctx)
	if kind == OpenAI && isLoopback(base) {
		tags := newRemote(serverRoot(base)+"/api/tags", new(int))
		useless := tags.unfit(ctx, local)
		models = slices.DeleteFunc(models, func(id string) bool { return useless[id] })
	}
	return models, nil
}

// CheckKey asks Anthropic whether a key works. That costs nothing. If Anthropic can't be
// reached, the key gets the benefit of the doubt.
func CheckKey(ctx context.Context, key string) error { return checkKey(ctx, ClaudeURL, key) }

func checkKey(ctx context.Context, base, key string) error {
	if strings.HasPrefix(key, "sk-ant-oat") {
		return notice.Errorf("That's a sign-in token, which stops working after a while. Save an API key instead: you can make one at platform.claude.com, under API keys.")
	}
	if strings.ContainsFunc(key, func(symbol rune) bool { return symbol <= ' ' || symbol > '~' }) {
		return notice.Errorf("That isn't an API key: it has spaces or unusual characters in it.")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	server := NewClaude(base, "", key, "", "", new(int)).server
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(server.url, "/messages")+"/models", nil)
	if err != nil {
		return err
	}
	request.Header = server.header
	response, err := server.client.Do(request)
	if err != nil {
		return nil
	}
	response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return notice.Errorf("Anthropic didn't accept this key, so it wasn't saved. Check that you copied all of it, and that it's still active.")
	}
	return nil
}

// unfit asks Ollama which of its models can't do the job: those for speech, those
// that can't call tools and, with local, those that run on its own servers. It's
// empty for other servers, and leaves out models Ollama doesn't describe.
func (r remote) unfit(ctx context.Context, local bool) map[string]bool {
	var result struct {
		Models []struct {
			Name         string   `json:"name"`
			RemoteHost   string   `json:"remote_host"`
			Capabilities []string `json:"capabilities"`
		} `json:"models"`
	}
	if !r.get(ctx, &result) {
		return nil
	}
	found := map[string]bool{}
	for _, model := range result.Models {
		can := model.Capabilities
		away := model.RemoteHost != "" || strings.HasSuffix(model.Name, "cloud")
		found[model.Name] = local && away || can != nil && (!slices.Contains(can, "tools") || slices.Contains(can, "speech"))
	}
	return found
}

// get reads JSON from the server into result, and returns whether that worked.
func (r remote) get(ctx context.Context, result any) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return false
	}
	req.Header = r.header
	resp, err := r.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(result) == nil
}

func (r remote) listModels(ctx context.Context) []string {
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if !r.get(ctx, &result) {
		return nil
	}
	var ids []string
	for _, item := range result.Data {
		id := strings.TrimSpace(item.ID)
		if id != "" && !strings.ContainsFunc(id, unicode.IsControl) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}
