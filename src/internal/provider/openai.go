package provider

import (
	"context"
	"encoding/base64"
	"io"
	"slices"
	"strings"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

// openAIChat talks to any server with OpenAI's chat completions format and tool
// calling.
type openAIChat struct {
	server remote
	model  string
	effort string

	// messages is the conversation so far, including the assistant's own replies
	// verbatim so servers that rely on their extra fields keep working.
	messages []map[string]any
	// calls are the latest reply's, waiting for an answer.
	calls []ToolCall
	// screens is where screen contents sit in messages, oldest first.
	screens []int
}

func NewOpenAI(base, model, key, effort string, calls *int) *openAIChat {
	server := newRemote(strings.TrimSuffix(base, "/")+"/chat/completions", calls)
	if key != "" {
		server.header.Set("Authorization", "Bearer "+key)
	}
	return &openAIChat{
		server: server, model: model, effort: effort,
		messages: []map[string]any{{"role": "system", "content": tool.Instructions + tool.OnScreen}},
	}
}

func (c *openAIChat) add(message map[string]any) { c.messages = append(c.messages, message) }

func (c *openAIChat) Say(text string) { c.add(map[string]any{"role": "user", "content": text}) }

func (c *openAIChat) Think(effort string) { c.effort = effort }

func (c *openAIChat) Cut(said string) {
	if said = strings.TrimSpace(said); said != "" {
		c.add(map[string]any{"role": "assistant", "content": said})
	}
}

func (c *openAIChat) Answer(results []tool.Result) {
	var image []byte
	for index, result := range results {
		c.screens = append(c.screens, len(c.messages))
		c.add(map[string]any{"role": "tool", "tool_call_id": c.calls[index].ID, "content": result.Text})
		if result.JPEG != nil {
			image = result.JPEG
		}
	}
	c.calls = nil
	if image != nil {
		// Tool messages can only hold text, so the picture follows as a user message.
		c.screens = append(c.screens, len(c.messages))
		c.add(map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "text", "text": "Screenshot after the last tool call."},
				map[string]any{"type": "image_url", "image_url": map[string]any{
					"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(image),
				}},
			},
		})
	}
	c.forgetOldScreens()
}

// forgetOldScreens keeps only the last few pictures: old ones are stale,
// costly, and mislead the model.
func (c *openAIChat) forgetOldScreens() {
	for len(c.screens) > 4 {
		message := c.messages[c.screens[0]]
		c.screens = c.screens[1:]
		if text, ok := message["content"].(string); ok && message["role"] == "tool" {
			first, _, _ := strings.Cut(text, "\n\n")
			message["content"] = phrase.Clipped(first, 500) + "\n(old screen removed)"
			continue
		}
		message["content"] = "(old screenshot removed)"
	}
}

func (c *openAIChat) Reply(ctx context.Context, heard func(string)) (Turn, error) {
	tools := make([]any, 0, len(tool.Definitions))
	for _, definition := range tool.Definitions {
		tools = append(tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name": definition.Name, "description": definition.Description, "parameters": definition.Schema,
			},
		})
	}
	request := map[string]any{"model": c.model, "messages": c.messages, "tools": tools, "stream": true}
	if c.effort != "" {
		request["reasoning_effort"] = c.effort
	}
	response, err := c.server.post(ctx, request)
	if err != nil {
		return Turn{}, explained(err)
	}
	defer response.Body.Close()

	var message map[string]any
	if strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		message, err = readDeltas(response.Body, heard)
	} else {
		message, err = wholeReply(response.Body, heard) // a server that doesn't stream
	}
	if err != nil {
		return Turn{}, err
	}
	if text, _ := message["content"].(string); message["tool_calls"] == nil && writtenCall(text) {
		return Turn{}, notice.Errorf("The model wrote a tool call as plain text, so nothing was run. Its server has to be set up for this model's " +
			"tool calls (llama.cpp: start it with --jinja), or the model can't call tools.")
	}
	c.add(message) // verbatim: some servers need their extra fields back
	reply := Turn{}
	reply.Text, _ = message["content"].(string)
	reply.Text = withoutThinking(reply.Text)
	calls, _ := message["tool_calls"].([]any)
	for _, item := range calls {
		call, _ := item.(map[string]any)
		function, _ := call["function"].(map[string]any)
		id, _ := call["id"].(string)
		name, _ := function["name"].(string)
		reply.Calls = append(reply.Calls, ToolCall{id, name, function["arguments"]})
	}
	c.calls = reply.Calls
	return reply, nil
}

// explained adds what to do about a refused request, where that's likely known.
func explained(err error) error {
	text := strings.ToLower(err.Error())
	if !strings.Contains(text, "http 4") {
		return err
	}
	switch {
	case strings.Contains(text, "image") || strings.Contains(text, "vision") || strings.Contains(text, "multimodal"):
		return notice.Errorf("%v\nIf this model can't see pictures, use --no-images.", err)
	case strings.Contains(text, "tool"):
		return notice.Errorf("%v\nTooLazy needs a model and server that support tool calling.", err)
	}
	return err
}

// writtenCall is whether a reply is a tool call that the server didn't recognize
// as one. Taking it for an answer would look as if the task were finished.
func writtenCall(text string) bool {
	text = strings.TrimSpace(text)
	for _, mark := range []string{"<tool_call>", "<|tool_call", "<function=", "<｜tool", "<|tool_calls_section_begin|>", "[TOOL_CALLS]"} {
		if strings.Contains(text, mark) {
			return true
		}
	}
	parsed, err := wire.Decode([]byte(text))
	call, ok := parsed.(map[string]any)
	name, _ := call["name"].(string)
	return err == nil && ok && tool.Known(name)
}

// wholeReply reads an answer that came in one piece.
func wholeReply(body io.Reader, heard func(string)) (map[string]any, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	parsed, err := wire.Decode(data)
	reply, _ := parsed.(map[string]any)
	choice := firstChoice(reply)
	message, ok := choice["message"].(map[string]any)
	if err != nil || !ok {
		return nil, notice.Errorf("The model server's reply wasn't in the expected format: %s", phrase.Clipped(string(data), 500))
	}
	if choice["finish_reason"] == "content_filter" {
		return nil, errFiltered
	}
	if choice["finish_reason"] == "length" && message["tool_calls"] == nil {
		return nil, errTruncated
	}
	if text, _ := message["content"].(string); withoutThinking(text) != "" {
		heard(withoutThinking(text))
	}
	return message, nil
}

// withoutThinking is a reply, or what there is of it so far, without the thinking
// that some servers leave at its start instead of sending it separately.
func withoutThinking(text string) string {
	const open, end = "<think>", "</think>"
	start := strings.TrimSpace(text)
	if start != "" && strings.HasPrefix(open, start) {
		return "" // may become the mark
	}
	if !strings.HasPrefix(start, open) {
		return text
	}
	_, answer, _ := strings.Cut(start, end)
	return strings.TrimLeft(answer, " \n")
}

var errFiltered = notice.Errorf("The model server's content filter ended the reply. Nothing was run.")

func firstChoice(reply map[string]any) map[string]any {
	choices, _ := reply["choices"].([]any)
	if len(choices) == 0 {
		return nil
	}
	choice, _ := choices[0].(map[string]any)
	return choice
}

// readDeltas puts a streamed message together.
func readDeltas(body io.Reader, heard func(string)) (map[string]any, error) {
	message := map[string]any{"role": "assistant"}
	finish, passed := "", 0
	err := readEvents(body, func(event map[string]any) (bool, error) {
		if problem := event["error"]; problem != nil {
			data, _ := wire.Encode(problem)
			return false, notice.Errorf("The model server reported a problem: %s", phrase.Clipped(string(data), 500))
		}
		choice := firstChoice(event)
		if reason, _ := choice["finish_reason"].(string); reason != "" {
			finish = reason
		}
		delta, _ := choice["delta"].(map[string]any)
		merge(message, delta)
		if piece, _ := delta["content"].(string); piece != "" {
			text, _ := message["content"].(string)
			if text = withoutThinking(text); len(text) > passed {
				heard(text[passed:])
				passed = len(text)
			}
		}
		return false, nil
	})
	if err != nil && finish == "" {
		return nil, err // it broke off, so what came may not be all of it
	}
	if finish == "content_filter" {
		return nil, errFiltered
	}
	if finish == "length" && message["tool_calls"] == nil {
		return nil, errTruncated
	}
	calls, _ := message["tool_calls"].([]any)
	for _, item := range calls {
		if call, ok := item.(map[string]any); ok {
			delete(call, "index") // only means something in a stream
			if _, ok := call["type"]; !ok {
				call["type"] = "function"
			}
		}
	}
	return message, nil
}

// growing are the fields that arrive in pieces. Others are complete at once, and
// some servers repeat them.
var growing = []string{"content", "arguments", "refusal", "reasoning", "reasoning_content"}

// merge adds a piece of a streamed message to what came before.
func merge(into, delta map[string]any) {
	for key, value := range delta {
		switch value := value.(type) {
		case nil:
		case string:
			if before, ok := into[key].(string); ok && slices.Contains(growing, key) {
				value = before + value
			}
			if _, known := into[key]; !known || value != "" {
				into[key] = value
			}
		case map[string]any:
			inner, ok := into[key].(map[string]any)
			if !ok {
				inner = map[string]any{}
				into[key] = inner
			}
			merge(inner, value)
		case []any:
			if key != "tool_calls" {
				before, _ := into[key].([]any)
				into[key] = append(before, value...)
				continue
			}
			calls, _ := into[key].([]any)
			for _, item := range value {
				if piece, ok := item.(map[string]any); ok {
					calls = mergeCall(calls, piece)
				}
			}
			into[key] = calls
		default:
			into[key] = value
		}
	}
}

// mergeCall adds a piece of a tool call to the call it belongs to. Servers number
// them, but some leave the number out, or give every call the same one.
func mergeCall(calls []any, piece map[string]any) []any {
	id, _ := piece["id"].(string)
	for _, item := range calls {
		call := item.(map[string]any)
		if known, _ := call["id"].(string); call["index"] == piece["index"] && (id == "" || id == known) {
			merge(call, piece)
			return calls
		}
	}
	call := map[string]any{}
	merge(call, piece)
	return append(calls, call)
}
