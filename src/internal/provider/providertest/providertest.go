// Package providertest simulates model servers.
package providertest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"toolazy/src/internal/wire"
)

// Server is a model server that gives canned answers, one per request, and keeps
// the requests.
type Server struct {
	*httptest.Server
	Requests []map[string]any
	Headers  []http.Header
}

// Script starts a server that gives these answers, sent as this content type.
func Script(t *testing.T, kind string, answers ...string) *Server {
	t.Helper()
	server := &Server{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		decoded, err := wire.Decode(body)
		if err != nil || len(server.Requests) >= len(answers) {
			t.Errorf("unexpected request %d: %v", len(server.Requests)+1, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answer := answers[len(server.Requests)]
		server.Requests = append(server.Requests, decoded.(map[string]any))
		server.Headers = append(server.Headers, r.Header)
		w.Header().Set("Content-Type", kind)
		io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	return server
}

// Events is a stream of server-sent events.
func Events(lines ...string) string { return "data: " + strings.Join(lines, "\n\ndata: ") + "\n\n" }

// The same two tool calls and goodbye, in each format models answer in.
const (
	DoIt = `{"steps":[{"do":"click","id":1}],"image":true}`
	Draw = `{"shapes":[{"shape":"circle","id":2,"label":"Then here"},{"shape":"note","id":2,"label":"Send it"}],"seconds":60}`
)

// Quoted is text as a JSON string.
func Quoted(text string) string { data, _ := wire.Encode(text); return string(data) }

// WholeCall is a tool call in OpenAI's format, all at once.
func WholeCall(name, arguments string) string {
	return fmt.Sprintf(`{"choices":[{"message":{"role":"assistant","reasoning_content":"hm","tool_calls":[{"id":"c","type":"function","function":{"name":%q,"arguments":%s}}]}}]}`, name, Quoted(arguments))
}

// StreamedCall is a tool call in OpenAI's format, in pieces.
func StreamedCall(name, arguments string) string {
	half := len(arguments) / 2
	return Events(
		`{"choices":[{"delta":{"role":"assistant","reasoning_content":"h"}}]}`, `{"choices":[{"delta":{"reasoning_content":"m"}}]}`,
		fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","type":"function","function":{"name":%q,"arguments":""}}]}}]}`, name),
		fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":%s}}]}}]}`, Quoted(arguments[:half])),
		fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":%s}}]}}]}`, Quoted(arguments[half:])),
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, "[DONE]")
}

// ClaudeCall is a tool call in Claude's format, in pieces.
func ClaudeCall(name, arguments string) string {
	half := len(arguments) / 2
	return Events(
		`{"type":"message_start","message":{}}`, `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"s1"}}`, `{"type":"content_block_stop","index":0}`,
		fmt.Sprintf(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"c","name":%q,"input":{}}}`, name),
		fmt.Sprintf(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":%s}}`, Quoted(arguments[:half])),
		fmt.Sprintf(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":%s}}`, Quoted(arguments[half:])),
		`{"type":"content_block_stop","index":1}`, `{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`, `{"type":"message_stop"}`)
}

// ClaudeText is a final answer in Claude's format.
func ClaudeText(text string) string {
	return Events(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%s}}`, Quoted(text)),
		`{"type":"content_block_stop","index":0}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`, `{"type":"message_stop"}`)
}

// StreamedText is a final answer in OpenAI's format, in pieces.
func StreamedText(text string) string {
	half := len(text) / 2
	return Events(fmt.Sprintf(`{"choices":[{"delta":{"content":%s}}]}`, Quoted(text[:half])),
		fmt.Sprintf(`{"choices":[{"delta":{"content":%s},"finish_reason":"stop"}]}`, Quoted(text[half:])), "[DONE]")
}
