package main

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/fixture"
	"toolazy/src/internal/mac"
)

// TestMain runs on the process's main thread, which reading the layout needs.
func TestMain(m *testing.M) {
	if kind := os.Getenv(fixtureVariable); kind != "" {
		fixture.Run(kind, os.Getenv(fixtureDisplay) == "2") // never returns
	}
	if !liveTests() {
		loadLayout()
		os.Exit(m.Run())
	}
	mac.Prepare()
	loadLayout()
	go func() { os.Exit(m.Run()) }()
	mac.Run()
}

// MARK: Steps

func stepFrom(t *testing.T, text string) (Step, error) {
	t.Helper()
	value, err := decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return parseStep(value.(map[string]any))
}

func TestParseStep(t *testing.T) {
	element := func(id int) Target { return Target{HasID: true, ID: id} }
	for text, want := range map[string]Step{
		`{"do":"click","id":"12"}`:               ClickStep{Target: element(12), Count: 1},
		`{"do":"double_click","x":1.5,"y":2}`:    ClickStep{Target: Target{X: 1.5, Y: 2}, Count: 2},
		`{"do":"right_click","id":3}`:            ClickStep{Target: element(3), Right: true, Count: 1},
		`{"do":"move","id":3}`:                   MoveStep{Target: element(3)},
		`{"do":"drag","id":1,"to_x":5,"to_y":6}`: DragStep{From: element(1), To: Target{X: 5, Y: 6}},
		`{"do":"scroll","dy":200}`:               ScrollStep{DY: 200},
		`{"do":"wait","seconds":9999}`:           WaitStep{Seconds: 30},
	} {
		if got, err := stepFrom(t, text); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %#v, %v", text, got, err)
		}
	}
	for _, text := range []string{
		`{"do":"click"}`, `{"do":"click","x":1}`, `{"do":"type"}`, `{"do":"explode"}`, `{}`, `{"do":"scroll"}`,
		`{"do":"click","x":"nan","y":1}`, `{"do":"click","x":"left","y":"top"}`,
	} {
		if got, err := stepFrom(t, text); err == nil {
			t.Errorf("%s: accepted as %#v", text, got)
		}
	}
}

func TestParseSteps(t *testing.T) {
	// Some models double-encode the array.
	got, err := parseSteps(`[{"do":"key","keys":"tab"}]`)
	if err != nil || !reflect.DeepEqual(got, []Step{KeyStep{Keys: "tab"}}) {
		t.Errorf("got %#v, %v", got, err)
	}
	wait, nope := map[string]any{"do": "wait"}, map[string]any{"do": "nope"}
	for _, value := range []any{nil, "{oops", []any{}, []any{"click"}, []any{wait, nope}} {
		if got, err := parseSteps(value); err == nil {
			t.Errorf("%v: accepted as %#v", value, got)
		}
	}
}

// MARK: Risk and keyboard

func TestRiskLabel(t *testing.T) {
	for _, label := range []string{"Send", "Delete Photo…", "Buy now", "Move to Trash", "Don’t Save", "PLACE ORDER"} {
		if riskLabel(label) == "" {
			t.Errorf("%q should ask", label)
		}
	}
	for _, label := range []string{"Save", "Cancel", "Sender", "Border", "Reorder", "Postpone", "", "Open Recent"} {
		if reason := riskLabel(label); reason != "" {
			t.Errorf("%q shouldn't ask: %s", label, reason)
		}
	}
}

func TestParseChord(t *testing.T) {
	for text, want := range map[string]struct {
		name      string
		modifiers Modifiers
	}{
		"cmd+shift+S": {"s", modCommand | modShift},
		"cmd + a":     {"a", modCommand},
		"?":           {"?", modShift},
		"backspace":   {"delete", 0},
	} {
		if chord, err := parseChord(text); err != nil || chord.Name != want.name || chord.Modifiers != want.modifiers {
			t.Errorf("%s: got %+v, %v", text, chord, err)
		}
	}
	if chord, err := parseChord("cmd++"); err != nil || chord.Name != "+" {
		t.Errorf("cmd++: got %+v, %v", chord, err)
	}
	for _, text := range []string{"hyper+a", "", "cmd+banana"} {
		if chord, err := parseChord(text); err == nil {
			t.Errorf("%q: accepted as %+v", text, chord)
		}
	}
}

func TestCharactersStayWhole(t *testing.T) {
	// A family emoji is seven code points, and é here is two.
	if got := len(mac.Characters("a👨‍👩‍👧‍👦e\u0301!")); got != 4 {
		t.Errorf("got %d characters", got)
	}
	if got := mac.Characters(""); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// MARK: Screen and elements

func TestSettling(t *testing.T) {
	start := time.Now()
	after := func(seconds float64) time.Time { return start.Add(time.Duration(seconds * float64(time.Second))) }
	for _, test := range []struct {
		now, changed float64
		want         bool
	}{
		{0.05, -5, false}, {0.16, -5, true}, {0.5, 0.45, false}, {0.6, 0.45, true}, {1.5, 1.49, true},
	} {
		if got := afterBatch.done(after(test.now), start, after(test.changed)); got != test.want {
			t.Errorf("%+v: got %v", test, got)
		}
	}
}

func TestCoordinatesRoundTrip(t *testing.T) {
	screen, grid := mac.Rect{W: 1512, H: 982}, mac.Rect{W: 1000, H: 1000}
	onScreen, onGrid := mac.Point{X: 756, Y: 491}, mac.Point{X: 500, Y: 500}
	if got := convert(onGrid, grid, screen); got != onScreen {
		t.Errorf("to screen: %v", got)
	}
	if got := convert(onScreen, screen, grid); got != onGrid {
		t.Errorf("to grid: %v", got)
	}
	if got := newScreen(mac.Display{Bounds: screen}); got.Width != 1280 || got.Height != 831 {
		t.Errorf("image is %dx%d", got.Width, got.Height)
	}
}

func TestIntersection(t *testing.T) {
	window := mac.Rect{X: 10, Y: 10, W: 100, H: 100}
	if got := window.Intersection(mac.Rect{X: 50, Y: 0, W: 100, H: 30}); got != (mac.Rect{X: 50, Y: 10, W: 60, H: 20}) {
		t.Errorf("overlap: %v", got)
	}
	if got := window.Intersection(mac.Rect{X: 300, Y: 300, W: 5, H: 5}); !got.Empty() {
		t.Errorf("apart: %v", got)
	}
}

func TestTidy(t *testing.T) {
	text := func(id int, label string) Element { return Element{ID: id, Role: roleText, Label: label} }
	button := Element{ID: 9, Role: "AXButton", Label: "Open"}
	ids := func(elements []Element) (found []int) {
		for _, element := range elements {
			found = append(found, element.ID)
		}
		return found
	}

	row := tidy(Element{ID: 1, Role: "AXRow"}, []Element{text(2, "Name"), button, text(3, "Size")})
	if !reflect.DeepEqual(ids(row), []int{1, 9}) || row[0].Label != "Name | Size" {
		t.Errorf("row: %+v", row)
	}
	if got := ids(tidy(Element{ID: 1, Role: "AXTextArea"}, []Element{text(2, "x")})); !reflect.DeepEqual(got, []int{1, 2}) {
		t.Errorf("text area: %v", got)
	}
	if got := ids(tidy(Element{ID: 1, Role: roleImage}, []Element{button})); !reflect.DeepEqual(got, []int{9}) {
		t.Errorf("unlabelled image: %v", got)
	}
}

func TestElementString(t *testing.T) {
	field := Element{ID: 3, Role: "AXTextField", Label: "Name", Value: "Ann", Focused: true}
	if got := field.String(); got != `[3] TextField "Name" = "Ann" (focused) (disabled)` {
		t.Error(got)
	}
}

// MARK: MCP

var testServer = MCPServer{Call: func(name string, _ map[string]any) ToolResult {
	return ToolResult{Text: "ran " + name, JPEG: []byte{1, 2, 3}}
}}

func TestMCP(t *testing.T) {
	for request, want := range map[string]string{
		`{"id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`: `"protocolVersion":"2024-11-05"`,
		`{"id":1,"method":"initialize","params":{"protocolVersion":"1999"}}`:       `"protocolVersion":"2025-11-25"`,
		`{"id":1,"method":"ping"}`:                                 `"result":{}`,
		`{"id":1,"method":"tools/list"}`:                           `"name":"show"`,
		`{"id":"a","method":"tools/call","params":{"name":"see"}}`: `{"content":[{"text":"ran see","type":"text"},{"data":"AQID","mimeType":"image/jpeg","type":"image"}],"isError":false}`,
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

// MARK: Command line

func TestParseCommand(t *testing.T) {
	got, err := parseCommand(strings.Fields("run --model m --app TextEdit --app Notes --grid --no-images --max-turns 3 --base-url https://x.test/v1 make a note"))
	want := command{
		name: "run", options: Options{Apps: []string{"TextEdit", "Notes"}, Grid: true},
		provider: openAI, model: "m", baseURL: "https://x.test/v1", maxTurns: 3, task: "make a note",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, line := range []string{
		"bogus", "run hi", "run --model", "see --what", "run --model m --max-turns 0", "run --model m --base-url ftp://x", "run --model m --base-url x",
		"run --model m --provider gemini", "run --provider claude --base-url http://localhost:1", "mcp --local", "see --speak",
	} {
		if got, err := parseCommand(strings.Fields(line)); err == nil {
			t.Errorf("%s: accepted as %+v", line, got)
		}
	}
}
