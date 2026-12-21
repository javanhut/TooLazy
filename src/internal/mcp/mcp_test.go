package mcp

import (
	"bytes"
	"strings"
	"testing"

	"toolazy/src/internal/tool"
	"toolazy/src/internal/version"
)

// MARK: MCP

var testServer = Server{Call: func(name string, _ map[string]any) tool.Result {
	return tool.Result{Text: "ran " + name, JPEG: []byte{1, 2, 3}}
}}

func TestMCP(t *testing.T) {
	for request, want := range map[string]string{
		`{"id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`: `"protocolVersion":"2024-11-05"`,
		`{"id":1,"method":"initialize","params":{"protocolVersion":"1999"}}`:       `"protocolVersion":"2025-11-25"`,
		`{"id":1,"method":"initialize"}`:                                           `"version":"` + version.Current.String() + `"`,
		`{"id":1,"method":"ping"}`:                                                 `"result":{}`,
		`{"id":1,"method":"tools/list"}`:                                           `"name":"show"`,
		`{"id":"a","method":"tools/call","params":{"name":"see"}}`:                 `{"content":[{"text":"ran see","type":"text"},{"data":"AQID","mimeType":"image/jpeg","type":"image"}],"isError":false}`,
		`{nope`:                              `"code":-32700`,
		`[]`:                                 `"code":-32700`,
		`{"id":1,"method":"resources/list"}`: `"code":-32601`,
		`{"id":1,"method":"tools/call","params":{"name":"rm"}}`: `"code":-32602`,
	} {
		var out bytes.Buffer
		testServer.Run(strings.NewReader(request), &out)
		if got := out.String(); !strings.Contains(got, want) || strings.Count(got, "\n") != 1 {
			t.Errorf("%s: got %s", request, got)
		}
	}
	for _, silent := range []string{`{"method":"notifications/initialized"}`, "\n", "\r\n"} {
		var out bytes.Buffer
		testServer.Run(strings.NewReader(silent), &out)
		if out.Len() != 0 {
			t.Errorf("%q: got %s", silent, out.String())
		}
	}
}
