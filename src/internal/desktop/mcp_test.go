//go:build darwin

package desktop

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image/jpeg"
	"io"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/mcp"
	"toolazy/src/internal/provider/providertest"
	"toolazy/src/internal/session"
	"toolazy/src/internal/tool"
)

// client is an AI app connected to a server, over pipes like the real ones.
type client struct {
	t   *testing.T
	in  *io.PipeWriter
	out *bufio.Reader
	end chan struct{}
}

func connect(t *testing.T, server mcp.Server) *client {
	fromClient, in := io.Pipe()
	out, toClient := io.Pipe()
	c := &client{t, in, bufio.NewReader(out), make(chan struct{})}
	go func() {
		server.Run(fromClient, toClient)
		toClient.Close()
		close(c.end)
	}()
	return c
}

func (c *client) send(line string) { io.WriteString(c.in, line+"\n") }

func (c *client) read() string {
	line, err := c.out.ReadString('\n')
	if err != nil {
		c.t.Fatalf("no reply: %v", err)
	}
	return line
}

// TestMCPClientUsesTheMac is what Claude or Cursor do: find the tools, look, act,
// draw, and be refused something.
func TestMCPClientUsesTheMac(t *testing.T) {
	fake := newFake()
	desktop := bench(t, fake, Options{Images: true})
	c := connect(t, mcp.Server{Call: func(name string, arguments map[string]any) tool.Result { return CallTool(desktop, name, arguments) },
		Begin: desktop.session.Begin, Cancel: desktop.session.Abort})
	ask := func(id, name, arguments string) string {
		c.send(`{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{"name":"` + name + `","arguments":` + arguments + `}}`)
		return c.read()
	}
	c.send(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	c.read()
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	c.send(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	for _, name := range []string{"see", "act", "show"} {
		if c.t.Failed(); name == "see" {
			if tools := c.read(); !strings.Contains(tools, `"name":"act"`) || !strings.Contains(tools, `"name":"show"`) {
				t.Errorf("tools: %.300s", tools)
			}
		}
	}
	for _, request := range []struct{ name, args string }{{"see", "{}"}, {"act", `{"steps":[{"do":"key","keys":"tab"}]}`}} {
		got := ask(`"default-`+request.name+`"`, request.name, request.args)
		var reply struct {
			Result struct {
				Content []struct {
					Type, MimeType string
					Data           []byte
				}
			}
		}
		if err := json.Unmarshal([]byte(got), &reply); err != nil {
			t.Fatal(err)
		}
		var frame []byte
		for _, part := range reply.Result.Content {
			if part.Type == "image" && part.MimeType == "image/jpeg" {
				frame = part.Data
			}
		}
		if _, err := jpeg.Decode(bytes.NewReader(frame)); err != nil {
			t.Errorf("%s default JPEG: %v", request.name, err)
		}
	}
	if got := ask("2", "see", `{"image":false}`); !strings.Contains(got, "Open") || strings.Contains(got, `"type":"image"`) {
		t.Errorf("see: %.300s", got)
	}
	if got := ask("3", "act", providertest.DoIt); !strings.Contains(got, "Clicked") || !strings.Contains(got, `"mimeType":"image/jpeg"`) || len(fake.did("click")) != 1 {
		t.Errorf("act: %.300s", got)
	}
	if got := ask("4", "show", providertest.Draw); !strings.Contains(got, "Shown") || len(fake.notes) != 1 {
		t.Errorf("show: %.300s", got)
	}
	if got := ask("5", "act", `{"steps":[{"do":"click","id":2}]}`); !strings.Contains(got, "did not approve") || len(fake.did("click")) != 1 {
		t.Errorf("Send without approval: %.300s", got)
	}
	desktop.marks.put(nil, time.Time{})
	c.in.Close()
	<-c.end
}

func TestMCPCancel(t *testing.T) {
	fake := newFake()
	desktop := bench(t, fake, Options{})
	started := make(chan string, 10)
	c := connect(t, mcp.Server{Call: func(name string, arguments map[string]any) tool.Result {
		started <- name
		return CallTool(desktop, name, arguments)
	}, Begin: desktop.session.Begin, Cancel: desktop.session.Abort})
	c.send(`{"id":1,"method":"tools/call","params":{"name":"act","arguments":{"steps":[{"do":"wait","seconds":30,"text":"never shown"},{"do":"click","id":1}]}}}`)
	c.send(`{"id":2,"method":"tools/call","params":{"name":"act","arguments":` + providertest.DoIt + `}}`)
	c.send(`{"id":3,"method":"tools/call","params":{"name":"see"}}`)
	<-started
	c.send(`{"id":"p","method":"ping"}`)
	if got := c.read(); !strings.Contains(got, `"id":"p"`) {
		t.Fatalf("no answer to a ping during a call: %s", got)
	}
	c.send(`{"method":"notifications/cancelled","params":{"requestId":2}}`)   // hasn't begun
	c.send(`{"method":"notifications/cancelled","params":{"requestId":"1"}}`) // another id
	began := time.Now()
	c.send(`{"method":"notifications/cancelled","params":{"requestId":1}}`)
	if got := c.read(); !strings.Contains(got, `"id":3`) || strings.Contains(got, `"isError":true`) {
		t.Errorf("after cancelling two calls, got %.300s", got)
	}
	t.Logf("from cancelling a running call to the result of the next: %v", time.Since(began))
	if len(fake.did("click")) != 0 {
		t.Error("a cancelled call clicked")
	}
	c.in.Close()
	<-c.end
}

// A client that cancels, or goes away, takes the question on the screen with it.
func TestMCPCancelClosesApproval(t *testing.T) {
	for _, leave := range []bool{false, true} {
		fake := newFake()
		asking := &waitingMac{fakeMac: fake, asked: make(chan struct{})}
		desktop := New(Options{}, asking, session.New(nil))
		c := connect(t, mcp.Server{Call: func(name string, arguments map[string]any) tool.Result { return CallTool(desktop, name, arguments) },
			Begin: desktop.session.Begin, Cancel: desktop.session.Abort})
		c.send(`{"id":1,"method":"tools/call","params":{"name":"act","arguments":{"steps":[{"do":"click","x":230,"y":110}]}}}`)
		c.read() // it has to look first
		c.send(`{"id":1,"method":"tools/call","params":{"name":"act","arguments":{"steps":[{"do":"click","id":2}]}}}`)
		<-asking.asked
		if !leave {
			c.send(`{"method":"notifications/cancelled","params":{"requestId":1}}`)
		}
		c.in.Close()
		go io.Copy(io.Discard, c.out)
		select {
		case <-c.end:
		case <-time.After(10 * time.Second):
			t.Fatal("the question stayed")
		}
		if len(fake.did("click")) != 0 {
			t.Error("clicked without an answer")
		}
	}
}

// waitingMac asks, and waits for an answer that never comes.
type waitingMac struct {
	*fakeMac
	asked chan struct{}
}

func (w *waitingMac) Approve(_, _, _ string, cancelled func() bool) mac.Answer {
	close(w.asked)
	for !cancelled() {
		pause(5)
	}
	return mac.Declined
}
