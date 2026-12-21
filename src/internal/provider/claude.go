package provider

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

// claudeChat talks to Claude's Messages API, or a server that offers the same.
//
// The conversation is only ever added to. Claude's thinking is tied to everything
// before it, so editing an old message would cost it that thinking, and the
// prompt cache too. Anthropic's server leaves old screens out by itself.
type claudeChat struct {
	server remote
	model  string
	effort string
	// official is whether this is Anthropic's own server. Others may not know its
	// newer options.
	official bool

	messages []map[string]any
	calls    []ToolCall
	// said is what goes into the next user message.
	said []any
}

// claudeBodyLimit is where we start leaving out old pictures ourselves, because
// the API refuses requests over 32 MB.
const claudeBodyLimit = 24 << 20

// NewClaude makes a conversation. token is for a sign-in instead of a key.
func NewClaude(base, model, key, token, effort string, calls *int) *claudeChat {
	server := newRemote(strings.TrimSuffix(strings.TrimSuffix(base, "/"), "/v1")+"/v1/messages", calls)
	server.header.Set("Anthropic-Version", "2026-10-21")
	switch {
	case key != "":
		server.header.Set("X-Api-Key", key)
	case token != "":
		server.header.Set("Authorization", "Bearer "+token)
	}
	chat := &claudeChat{server: server, model: model, effort: effort, official: IsAnthropic(base)}
	if chat.official {
		betas := []string{"context-management-2025-06-27"}
		if chat.fallsBack() {
			betas = append(betas, "server-side-fallback-2026-07-01")
		}
		if chat.givesUpdates() {
			betas = append(betas, "thinking-display-updates-2026-08-18")
		}
		server.header.Set("Anthropic-Beta", strings.Join(betas, ","))
	}
	return chat
}

// IsAnthropic is whether an address is Anthropic's own API.
func IsAnthropic(base string) bool {
	address, err := url.Parse(base)
	return err == nil && address.Scheme == "https" && address.Host == "api.anthropic.com"
}

func (c *claudeChat) isOneOf(families ...string) bool {
	for _, family := range families {
		if c.model == family || strings.HasPrefix(c.model, family+"-") {
			return true
		}
	}
	return false
}

// fallsBack is whether Anthropic may answer with another model what this one's
// safety classifiers decline.
func (c *claudeChat) fallsBack() bool {
	return c.isOneOf("claude-fable-5", "claude-mythos-5-1", "claude-mythos-5-2", "claude-opus-5", "claude-sonnet-5-5")
}

// givesUpdates is whether the model says what it's doing as progress updates.
func (c *claudeChat) givesUpdates() bool {
	return c.isOneOf("claude-fable-5", "claude-mythos-5", "claude-opus-5-5", "claude-sonnet-5-5")
}

func textBlock(text string) map[string]any { return map[string]any{"type": "text", "text": text} }

func (c *claudeChat) Say(text string) { c.said = append(c.said, textBlock(text)) }

func (c *claudeChat) Think(effort string) { c.effort = effort }

func (c *claudeChat) Cut(said string) {
	if said = strings.TrimSpace(said); said != "" {
		c.messages = append(c.messages, map[string]any{"role": "assistant", "content": []any{textBlock(said)}})
	}
}

func (c *claudeChat) Answer(results []tool.Result) {
	var loose []any
	for index, result := range results {
		content := []any{textBlock(phrase.OrElse(result.Text, "(nothing)"))}
		if result.JPEG != nil {
			picture := map[string]any{"type": "image", "source": map[string]any{
				"type": "base64", "media_type": "image/jpeg", "data": base64.StdEncoding.EncodeToString(result.JPEG),
			}}
			if result.IsError {
				loose = append(loose, picture) // the result of a failed call can only hold text
			} else {
				content = append(content, picture)
			}
		}
		answer := map[string]any{"type": "tool_result", "tool_use_id": c.calls[index].ID, "content": content}
		if result.IsError {
			answer["is_error"] = true
		}
		c.said = append(c.said, answer)
	}
	c.said = append(c.said, loose...)
	c.calls = nil
}

func (c *claudeChat) request() map[string]any {
	tools := make([]any, 0, len(tool.Definitions))
	for _, definition := range tool.Definitions {
		tool := map[string]any{
			"name": definition.Name, "description": definition.Description, "input_schema": definition.Schema,
		}
		if c.official {
			tool["eager_input_streaming"] = true
		}
		tools = append(tools, tool)
	}
	request := map[string]any{
		"model": c.model, "max_tokens": 64000, "stream": true,
		"system": tool.Instructions + tool.OnScreen, "tools": tools, "messages": c.messages,
	}
	if c.effort != "" {
		request["output_config"] = map[string]any{"effort": c.effort}
	}
	if !c.official {
		return request
	}
	request["cache_control"] = map[string]any{"type": "ephemeral"}
	request["context_management"] = map[string]any{"edits": []any{map[string]any{
		"type":    "clear_tool_uses_20250919",
		"trigger": map[string]any{"type": "input_tokens", "value": 50000},
		"keep":    map[string]any{"type": "tool_uses", "value": 4},
		// Each time, the cache starts again from there, so make it worth it.
		"clear_at_least": map[string]any{"type": "input_tokens", "value": 10000},
	}}}
	if c.fallsBack() {
		request["fallbacks"] = "default"
	}
	if c.givesUpdates() {
		request["thinking"] = map[string]any{"type": "adaptive", "display": "updates"}
	}
	return request
}

func (c *claudeChat) Reply(ctx context.Context, heard func(string)) (Turn, error) {
	if len(c.said) > 0 {
		c.messages = append(c.messages, map[string]any{"role": "user", "content": c.said})
		c.said = nil
	}
	if body, err := wire.Encode(c.messages); err == nil && len(body) > claudeBodyLimit {
		c.shrink()
	}
	response, err := c.server.post(ctx, c.request())
	if err != nil {
		return Turn{}, err
	}
	defer response.Body.Close()

	reading := claudeReading{heard: heard}
	if err := readEvents(response.Body, reading.event); err != nil {
		return Turn{}, err
	}
	switch reading.stop {
	case "refusal":
		return Turn{}, notice.Errorf("Claude's safety checks declined this%s. Nothing more was run.", reading.refusal)
	case "model_context_window_exceeded":
		return Turn{}, notice.Errorf("This conversation is too long for the model. Start a new one.")
	}
	content, reply := reading.finish()
	if reading.stop == "max_tokens" && len(reply.Calls) == 0 {
		return Turn{}, errTruncated
	}
	if len(content) > 0 {
		c.messages = append(c.messages, map[string]any{"role": "assistant", "content": content})
	}
	c.calls = reply.Calls
	return reply, nil
}

// shrink takes out all but the latest pictures. Thinking is tied to the messages
// before it, so it has to go with them.
func (c *claudeChat) shrink() {
	for index, message := range c.messages {
		blocks, _ := message["content"].([]any)
		var kept []any
		for _, item := range blocks {
			block := item.(map[string]any)
			switch block["type"] {
			case "thinking", "redacted_thinking":
				continue
			case "image":
				if index < len(c.messages)-4 {
					continue
				}
			case "tool_result":
				if content, _ := block["content"].([]any); len(content) > 1 && index < len(c.messages)-4 {
					block["content"] = content[:1]
				}
			}
			kept = append(kept, block)
		}
		if len(kept) == 0 {
			kept = []any{textBlock("(removed)")}
		}
		message["content"] = kept
	}
}

// claudeReading puts a streamed message together.
type claudeReading struct {
	heard   func(string)
	blocks  []map[string]any
	inputs  []string // the JSON of each block's tool input so far
	stop    string
	refusal string
}

func (r *claudeReading) event(event map[string]any) (done bool, err error) {
	switch event["type"] {
	case "error":
		data, _ := wire.Encode(event["error"])
		return false, notice.Errorf("The model server reported a problem: %s", phrase.Clipped(string(data), 500))
	case "content_block_start":
		block, _ := event["content_block"].(map[string]any)
		if block == nil {
			return false, notice.Errorf("The model server's reply wasn't in the expected format.")
		}
		r.blocks, r.inputs = append(r.blocks, block), append(r.inputs, "")
	case "content_block_delta":
		if len(r.blocks) == 0 {
			return false, notice.Errorf("The model server's reply wasn't in the expected format.")
		}
		block := r.blocks[len(r.blocks)-1]
		delta, _ := event["delta"].(map[string]any)
		for _, key := range []string{"text", "thinking", "signature"} {
			if piece, ok := delta[key].(string); ok {
				before, _ := block[key].(string)
				block[key] = before + piece
				if key == "text" && piece != "" { // thinking isn't for the person
					r.heard(piece)
				}
			}
		}
		if piece, ok := delta["partial_json"].(string); ok {
			r.inputs[len(r.inputs)-1] += piece
		}
	case "content_block_stop":
		if len(r.blocks) == 0 {
			return false, nil
		}
		// What comes next is a new thought, even if the text doesn't end like one.
		if r.blocks[len(r.blocks)-1]["type"] == "text" {
			r.heard("\n")
		}
	case "message_delta":
		delta, _ := event["delta"].(map[string]any)
		r.stop, _ = delta["stop_reason"].(string)
		if details, _ := delta["stop_details"].(map[string]any); details != nil {
			if category, _ := details["category"].(string); category != "" {
				r.refusal = " (" + category + ")"
			}
		}
	case "message_stop":
		return true, nil
	}
	return false, nil
}

// finish returns the blocks to send back next time, and what they say.
func (r *claudeReading) finish() ([]any, Turn) {
	handedOver := -1 // where another model took over
	for index, block := range r.blocks {
		if block["type"] == "fallback" {
			handedOver = index
		}
	}
	var content []any
	var reply Turn
	var text []string
	for index, block := range r.blocks {
		switch block["type"] {
		case "thinking", "redacted_thinking":
			if index < handedOver {
				continue
			}
		case "text":
			said, _ := block["text"].(string)
			if said == "" {
				continue // the API refuses empty text
			}
			text = append(text, said)
		case "tool_use":
			if index < handedOver {
				continue
			}
			call := ToolCall{Arguments: block["input"]}
			call.ID, _ = block["id"].(string)
			call.Name, _ = block["name"].(string)
			if r.inputs[index] != "" {
				arguments, ok := ParseArguments(r.inputs[index])
				if ok {
					block["input"], call.Arguments = arguments, arguments
				} else {
					block["input"], call.Arguments = map[string]any{}, r.inputs[index]
				}
			}
			reply.Calls = append(reply.Calls, call)
		}
		content = append(content, block)
	}
	reply.Text = strings.Join(text, "")
	return content, reply
}
