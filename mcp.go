package main

import (
	"bufio"
	"encoding/base64"
	"io"
	"slices"
	"strings"
)

// mcpVersions are the Model Context Protocol revisions we speak, newest first.
// An unknown request falls back to the newest.
var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// MCPServer speaks Model Context Protocol over stdio: one JSON-RPC message per
// line. Only protocol messages may go to stdout.
type MCPServer struct {
	Call ToolCaller
}

// Run reads requests from in and writes replies to out until the reader ends.
func (s MCPServer) Run(in io.Reader, out io.Writer) {
	// No fixed line cap: a screenshot's base64 can be megabytes.
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadString('\n')
		if strings.TrimSpace(line) != "" {
			if reply, ok := s.handle(line); ok {
				if data, encodeErr := encode(reply); encodeErr != nil {
					logf("Couldn't encode a reply: %v", encodeErr)
				} else if _, writeErr := out.Write(append(data, '\n')); writeErr != nil {
					return // client went away
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// handle answers one line. The bool is false for notifications, which get no
// reply.
func (s MCPServer) handle(line string) (map[string]any, bool) {
	parsed, err := decode([]byte(line))
	if err != nil {
		return mcpError(nil, -32700, "Parse error"), true
	}
	message, ok := parsed.(map[string]any)
	if !ok {
		return mcpError(nil, -32700, "Parse error"), true
	}
	id, hasID := message["id"]
	method, ok := message["method"].(string)
	if !hasID || !ok {
		return nil, false // notification or response
	}
	params, _ := message["params"].(map[string]any)

	switch method {
	case "initialize":
		version, _ := params["protocolVersion"].(string)
		if !slices.Contains(mcpVersions, version) {
			version = mcpVersions[0]
		}
		return mcpResult(id, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "toolazy", "version": "0.1.0"},
			"instructions":    instructions,
		}), true
	case "ping":
		return mcpResult(id, map[string]any{}), true
	case "tools/list":
		tools := make([]any, 0, len(toolDefs))
		for _, definition := range toolDefs {
			tools = append(tools, map[string]any{
				"name": definition.Name, "description": definition.Description, "inputSchema": definition.Schema,
				"annotations": map[string]any{"readOnlyHint": definition.ReadOnly, "openWorldHint": true},
			})
		}
		return mcpResult(id, map[string]any{"tools": tools}), true
	case "tools/call":
		name, _ := params["name"].(string)
		if !isTool(name) {
			return mcpError(id, -32602, "Unknown tool"), true
		}
		arguments, _ := params["arguments"].(map[string]any)
		if arguments == nil {
			arguments = map[string]any{}
		}
		result := s.Call(name, arguments)
		content := []any{map[string]any{"type": "text", "text": result.Text}}
		if result.JPEG != nil {
			content = append(content, map[string]any{
				"type": "image", "data": base64.StdEncoding.EncodeToString(result.JPEG), "mimeType": "image/jpeg",
			})
		}
		return mcpResult(id, map[string]any{"content": content, "isError": result.IsError}), true
	default:
		return mcpError(id, -32601, "Method not found: "+method), true
	}
}

func mcpResult(id any, result map[string]any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

func mcpError(id any, code int, message string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0", "id": id,
		"error": map[string]any{"code": code, "message": message},
	}
}
