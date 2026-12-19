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
	return server.listModels(ctx), nil
}

func (r remote) listModels(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return nil
	}
	req.Header = r.header
	resp, err := r.client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&result) != nil {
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
