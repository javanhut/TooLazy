//go:build darwin

package desktop

import (
	"reflect"
	"testing"

	"toolazy/src/internal/wire"
)

// MARK: Steps

func stepFrom(t *testing.T, text string) (Step, error) {
	t.Helper()
	value, err := wire.Decode([]byte(text))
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
		`{"do":"click","at":[1.5,"2"]}`:          ClickStep{Target: Target{X: 1.5, Y: 2}, Count: 1},
		`{"do":"drag","at":[1,2],"to":[3,4]}`:    DragStep{From: Target{X: 1, Y: 2}, To: Target{X: 3, Y: 4}},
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
		`{"do":"click","at":[1]}`, `{"do":"drag","at":[1,2]}`, `{"do":"click"}`, `{"do":"click","x":1}`, `{"do":"type"}`, `{"do":"explode"}`, `{}`, `{"do":"scroll"}`,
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
