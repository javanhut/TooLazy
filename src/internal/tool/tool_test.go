package tool

import (
	"slices"
	"testing"
)

// TestPropertiesSortAsWritten keeps names in an order that a model held to the
// alphabetical one can follow. See Definitions.
func TestPropertiesSortAsWritten(t *testing.T) {
	for _, test := range []struct {
		tool, list string
		written    []string
	}{
		{"act", "steps", []string{"at", "to"}},
		{"act", "steps", []string{"id", "to_id"}},
		{"show", "shapes", []string{"at", "size", "words"}},
		{"show", "shapes", []string{"at", "to", "words"}},
		{"show", "shapes", []string{"id", "words"}},
		{"show", "shapes", []string{"points", "words"}},
		{"show", "shapes", []string{"link", "words"}},
	} {
		index := slices.IndexFunc(Definitions, func(definition Definition) bool { return definition.Name == test.tool })
		list := Definitions[index].Schema["properties"].(map[string]any)[test.list].(map[string]any)
		properties := list["items"].(map[string]any)["properties"].(map[string]any)
		for _, name := range test.written {
			if properties[name] == nil {
				t.Errorf("%s has no %s", test.tool, name)
			}
		}
		if !slices.IsSorted(test.written) {
			t.Errorf("%s: a model can't write %v in this order", test.tool, test.written)
		}
	}
}

// TestOnlyOnScreen keeps the tools for captions and the camera away from other AI
// apps, whose TooLazy has neither.
func TestOnlyOnScreen(t *testing.T) {
	if !Known("captions") || ForApps("captions") || !ForApps("show") || ForApps("nope") {
		t.Fatal("captions is offered to the wrong ones")
	}
	if !Known("camera_off") || ForApps("camera_off") {
		t.Fatal("camera_off is offered to the wrong ones")
	}
}
