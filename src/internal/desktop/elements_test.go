//go:build darwin

package desktop

import (
	"reflect"
	"testing"
)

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
