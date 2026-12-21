package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fake is a TooLazy that gives every request the same answer. It returns the socket
// and what was asked last.
func fake(t *testing.T, folder, name, answer string) (string, *string) {
	t.Helper()
	path, asked := filepath.Join(folder, name), new(string)
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(connection).ReadString('\n')
			*asked = strings.TrimSpace(line)
			io.WriteString(connection, answer+"\n")
			connection.Close()
		}
	}()
	return path, asked
}

func TestRunningAndAsking(t *testing.T) {
	folder, err := os.MkdirTemp("", "tl") // short, because a socket's path has to be
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	fake(t, folder, "1.sock", `{"state":{"pid":1,"mode":"mcp"}}`)
	fake(t, folder, "2.sock", `{"state":{"pid":2,"mode":"run"}}`)
	path, asked := fake(t, folder, "3.sock", `{"state":{"pid":3,"mode":"run","opened":true},"error":"No."}`)
	fake(t, folder, "4.sock", `{"state":{"pid":4,"mode":"run","opened":true,"settings":{"model":"m","apps":["Notes"]}}}`)
	os.WriteFile(filepath.Join(folder, "5.sock"), nil, 0o600) // nobody there

	var order []int
	all := running(folder)
	for _, one := range all {
		order = append(order, one.PID)
	}
	if fmt.Sprint(order) != "[4 2 1]" {
		t.Errorf("got %v", order)
	}
	if first := all[0]; first.Settings.Model != "m" || first.Settings.Apps[0] != "Notes" || first.socket == "" {
		t.Errorf("got %+v", first)
	}
	if _, err := ask(path, request{Set: map[string]any{"apps": []string{}}}, quick); err == nil || err.Error() != "No." {
		t.Errorf("got %v", err)
	}
	if *asked != `{"set":{"apps":[]}}` {
		t.Errorf("asked %s", *asked)
	}
	none := "" // which must not be left out
	if ask(path, request{Key: &none}, quick); *asked != `{"key":""}` {
		t.Errorf("asked %s", *asked)
	}
	if _, err := ask(filepath.Join(folder, "5.sock"), request{}, quick); err == nil {
		t.Error("nobody answered")
	}
}
