// Package mcp serves the tools over Model Context Protocol.
package mcp

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/version"
	"toolazy/src/internal/wire"
)

// mcpVersions are the Model Context Protocol revisions we speak, newest first.
// An unknown request falls back to the newest.
var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// Server speaks Model Context Protocol over stdio: one JSON-RPC message per
// line. Only protocol messages may go to stdout.
type Server struct {
	Call tool.Caller
	// InkOnly exposes only the portable drawing service.
	InkOnly      bool
	Instructions string
	// Begin is called before each tool call, and Cancel to end the one running.
	// Both may be nil.
	Begin, Cancel func()
}

// farewell is how long calls may go on once the client has closed the connection.
// A moment, so a script that only sends requests still gets its answers.
const farewell = 2 * time.Second

// Run reads requests from in and writes replies to out until the reader ends. Tool
// calls run one after another beside the reading, so a client can cancel one.
func (s Server) Run(in io.Reader, out io.Writer) {
	calls := &mcpCalls{server: s, out: out}
	calls.changed = sync.NewCond(&calls.mu)
	done := make(chan struct{})
	go func() {
		calls.work()
		close(done)
	}()
	// No fixed line cap: arguments can be long.
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadString('\n')
		if strings.TrimSpace(line) != "" {
			calls.receive(line)
		}
		if err != nil {
			break
		}
	}
	calls.close(false)
	select {
	case <-done:
		return
	case <-time.After(farewell):
	}
	// Nobody is left to see what it does.
	calls.close(true)
	select {
	case <-done:
	case <-time.After(farewell):
	}
}

// mcpCalls are the tool calls of one connection.
type mcpCalls struct {
	server Server

	writing sync.Mutex
	out     io.Writer

	mu        sync.Mutex
	changed   *sync.Cond
	waiting   []map[string]any
	running   string // the id of the call being run, or ""
	cancelled bool   // the client doesn't want its result any more
	closed    bool
}

func (c *mcpCalls) write(reply map[string]any) {
	data, err := wire.Encode(reply)
	if err != nil {
		notice.Logf("Couldn't encode a reply: %v", err)
		return
	}
	c.writing.Lock()
	defer c.writing.Unlock()
	c.out.Write(append(data, '\n')) // if the client went away, reading ends too
}

// callID tells 1 from "1", which JSON-RPC sees as different.
func callID(id any) string { return fmt.Sprintf("%T %v", id, id) }

// receive answers one line, or queues it if it's a tool call.
func (c *mcpCalls) receive(line string) {
	parsed, err := wire.Decode([]byte(line))
	message, ok := parsed.(map[string]any)
	if err != nil || !ok {
		c.write(mcpError(nil, -32700, "Parse error"))
		return
	}
	method, _ := message["method"].(string)
	if _, asks := message["id"]; !asks || method == "" { // a notification or response
		if params, _ := message["params"].(map[string]any); method == "notifications/cancelled" && params["requestId"] != nil {
			c.cancel(callID(params["requestId"]))
		}
		return
	}
	if method != "tools/call" {
		c.write(c.server.answer(message))
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting = append(c.waiting, message)
	c.changed.Signal()
}

// cancel ends a call, or forgets it if it hasn't begun. It gets no reply, as the
// protocol wants.
func (c *mcpCalls) cancel(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting = slices.DeleteFunc(c.waiting, func(message map[string]any) bool { return callID(message["id"]) == id })
	if c.running == id {
		c.stop()
	}
}

// stop ends the running call. The caller holds the lock.
func (c *mcpCalls) stop() {
	c.cancelled = true
	if c.server.Cancel != nil {
		c.server.Cancel()
	}
}

// close says no more calls will come. With now, it drops the ones there are.
func (c *mcpCalls) close(now bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if now {
		c.waiting = nil
		if c.running != "" {
			c.stop()
		}
	}
	c.changed.Signal()
}

// work runs the calls until there are none left and none will come.
func (c *mcpCalls) work() {
	for {
		c.mu.Lock()
		for len(c.waiting) == 0 && !c.closed {
			c.changed.Wait()
		}
		if len(c.waiting) == 0 {
			c.mu.Unlock()
			return
		}
		message := c.waiting[0]
		c.waiting, c.running, c.cancelled = c.waiting[1:], callID(message["id"]), false
		if c.server.Begin != nil {
			c.server.Begin() // while a cancellation has to wait, so it can't be undone
		}
		c.mu.Unlock()

		reply := c.server.answer(message)

		c.mu.Lock()
		unwanted := c.cancelled
		c.running = ""
		c.mu.Unlock()
		if !unwanted {
			c.write(reply)
		}
	}
}

// answer answers one request.
func (s Server) answer(message map[string]any) map[string]any {
	id, method := message["id"], message["method"]
	params, _ := message["params"].(map[string]any)

	switch method {
	case "initialize":
		instructions := s.Instructions
		if instructions == "" {
			instructions = tool.Instructions
		}
		protocol, _ := params["protocolVersion"].(string)
		if !slices.Contains(mcpVersions, protocol) {
			protocol = mcpVersions[0]
		}
		return mcpResult(id, map[string]any{
			"protocolVersion": protocol,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "toolazy", "version": version.Current.String()},
			"instructions":    instructions,
		})
	case "ping":
		return mcpResult(id, map[string]any{})
	case "tools/list":
		tools := make([]any, 0, len(tool.Definitions))
		for _, definition := range tool.Definitions {
			if definition.OnScreen || s.InkOnly && definition.Name != "ink" {
				continue // there are no replies of ours on the screen
			}
			tools = append(tools, map[string]any{
				"name": definition.Name, "description": definition.Description, "inputSchema": definition.Schema,
				"annotations": map[string]any{"readOnlyHint": definition.ReadOnly, "openWorldHint": true},
			})
		}
		return mcpResult(id, map[string]any{"tools": tools})
	case "tools/call":
		name, _ := params["name"].(string)
		if !tool.ForApps(name) || s.InkOnly && name != "ink" {
			return mcpError(id, -32602, "Unknown tool")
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
		return mcpResult(id, map[string]any{"content": content, "isError": result.IsError})
	default:
		return mcpError(id, -32601, "Method not found: "+method.(string))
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
