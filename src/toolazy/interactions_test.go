package main

import (
	"strings"
	"testing"
	"time"

	"toolazy/src/internal/mac"
)

// A synthetic AX node doubles as its own child array.
type axFixture struct {
	info     mac.Info
	parent   *axFixture
	children []*axFixture
}

func axNode(role, label string, children ...*axFixture) *axFixture {
	n := &axFixture{info: mac.Info{Role: role, Label: label, Frame: mac.Rect{W: 100, H: 40}}, children: children}
	for _, child := range children {
		child.parent = n
	}
	return n
}
func (n *axFixture) Info() mac.Info                          { return n.info }
func (n *axFixture) InfoAndChildren() (mac.Info, *axFixture) { return n.info, n }
func (n *axFixture) Parent() *axFixture                      { return n.parent }
func (n *axFixture) Len() int                                { return len(n.children) }
func (n *axFixture) At(i int) *axFixture                     { return n.children[i] }
func (n *axFixture) Release()                                {}
func (n *axFixture) Retain() *axFixture                      { return n }
func (n *axFixture) Same(other *axFixture) bool              { return n == other }

func TestPageDialogStopsBatch(t *testing.T) {
	okButton := axNode("AXButton", "OK")
	dialog := axNode("AXGroup", "Delete file?", axNode("AXGroup", "", axNode(roleText, "Report.pdf"), okButton))
	dialog.info.Subrole = "AXApplicationAlertDialog"
	web := axNode("AXWebArea", "", axNode("AXGroup", "", dialog))
	if focusedDialog(okButton) != dialog {
		t.Fatal("missed focused dialog")
	}
	found, ok := findPageDialog(web, web.info.Frame)
	if !ok || found != dialog {
		t.Fatal("missed dialog without focus")
	}
	message := textInside(found)
	if message != "Delete file? Report.pdf" {
		t.Fatal(message)
	}
	if assessClick(place{dialog: message, inDialog: true}, button("OK"), "").danger != risky {
		t.Fatal("lost risk in dialog title")
	}

	fake := newFake()
	d := bench(t, fake, Options{})
	fake.onDo = func(action string) {
		if strings.HasPrefix(action, "release") {
			fake.focused.Dialog, fake.focused.DialogText = 12, message
		}
	}
	report, ok := act(t, d, `[{"do":"click","id":1},{"do":"key","keys":"return"}]`)
	if ok || !strings.Contains(report, message) || len(fake.did("key")) > 0 {
		t.Fatal(report)
	}
}

func TestPageDialogSelection(t *testing.T) {
	dialog := axNode("AXGroup", "Dialog")
	web := axNode("AXWebArea", "", dialog)
	for _, subrole := range []string{"", "AXApplicationAlert", "AXDialog", "AXApplicationDialog", "AXAlertDialog"} {
		dialog.info.Subrole = subrole
		_, ok := findPageDialog(web, web.info.Frame)
		if ok != strings.HasSuffix(subrole, "Dialog") {
			t.Errorf("subrole %q returned %v", subrole, ok)
		}
	}
	dialog.info.Frame.X = 200
	if _, ok := findPageDialog(web, web.info.Frame); ok {
		t.Fatal("offscreen dialog")
	}
	dialog.info.Frame = mac.Rect{}
	if _, ok := findPageDialog(web, web.info.Frame); ok {
		t.Fatal("hidden dialog")
	}
}

func TestRecycledRowAndButton(t *testing.T) {
	name := axNode(roleText, "")
	name.info.Value = strings.Repeat("x", 250) + "A"
	open := axNode("AXButton", "Open")
	cell := axNode("AXCell", "", name)
	row := axNode("AXRow", "Item", cell, open)
	r := elementReader{currentRows: map[int]rowTarget{}, deadline: time.Now().Add(readDeadline)}
	ids := map[*axFixture]int{row: 1, name: 2, open: 3}
	visitElements(&r, func(n *axFixture) int { return ids[n] }, row, row.info.Frame, 0, nil)
	if len(r.output) != 2 || r.output[0].ID != 1 || r.output[1].ID != 3 {
		t.Fatalf("unexpected listing: %v", r.output)
	}
	snapshot := r.currentRows[1].row
	for _, ref := range []*axFixture{row, open} {
		target := r.currentRows[ids[ref]]
		if target.row == nil || target.row != snapshot {
			t.Fatal("missing row binding")
		}
		row.info.Frame.Y += 40
		open.info.Focused = !open.info.Focused
		if !matchesRow(row, ref, target) {
			t.Fatal("moving or focusing invalidated row")
		}
		old := name.info.Value
		name.info.Value = strings.Repeat("x", 250) + "B"
		if matchesRow(row, ref, target) {
			t.Errorf("accepted recycled target at %d", target.index)
		}
		name.info.Value = old
	}
	row.children[1] = axNode("AXButton", "Open")
	if matchesRow(row, open, rowTarget{snapshot, 3}) {
		t.Fatal("accepted detached button")
	}
	snapshot.incomplete = true
	if matchesRow(row, row, rowTarget{snapshot, 0}) {
		t.Fatal("accepted partial snapshot")
	}
}

func TestRecycledRowNumbers(t *testing.T) {
	old := &rowSnapshot{rootID: 1, parts: []rowPart{{role: "AXRow", label: "A", children: 1}, {role: "AXButton", label: "Open"}}}
	now := &rowSnapshot{rootID: 1, parts: []rowPart{{role: "AXRow", label: "B", children: 1}, {role: "AXButton", label: "Open"}}}
	r := elementReader{
		lastID: 3, refs: map[int]mac.Ref{1: 1, 2: 2, 3: 3},
		seen:        idTable{1: {{id: 1}, {id: 2}, {id: 3}}},
		rows:        map[int]rowTarget{1: {old, 0}, 2: {old, 1}},
		currentRows: map[int]rowTarget{1: {now, 0}, 2: {now, 1}},
		output:      []Element{{ID: 1}, {ID: 2}, {ID: 3}},
	}
	r.refreshRowIDs()
	if r.output[0].ID != 4 || r.output[1].ID != 5 || r.output[2].ID != 3 || now.rootID != 4 || r.rows[5].row != now || r.rows[2].row != nil || r.seen[1][1].id != 5 {
		t.Fatal("stale numbers", r.output, r.rows)
	}
}

type rowFixtureHost struct {
	*fakeMac
	row, send *axFixture
	binding   rowTarget
}

func (h *rowFixtureHost) Live(id int) (live, bool) {
	if id == sendButton && !matchesRow(h.row, h.send, h.binding) {
		return live{}, false
	}
	return h.fakeMac.Live(id)
}

func TestRecycledRowDuringApproval(t *testing.T) {
	name := axNode(roleText, "Alice")
	send := axNode("AXButton", "Send")
	row := axNode("AXRow", "", name, send)
	r := elementReader{currentRows: map[int]rowTarget{}, deadline: time.Now().Add(readDeadline)}
	ids := map[*axFixture]int{row: 6, name: 7, send: sendButton}
	visitElements(&r, func(n *axFixture) int { return ids[n] }, row, row.info.Frame, 0, nil)
	h := &rowFixtureHost{newFake(), row, send, r.currentRows[sendButton]}
	d := newDesktop(Options{}, h, newSession(nil))
	if _, err := d.See(false, 0); err != nil {
		t.Fatal(err)
	}
	h.answer = func() mac.Answer {
		name.info.Label = "Bob"
		return mac.Allowed
	}
	report, ok := act(t, d, `[{"do":"click","id":2}]`)
	if ok || len(h.asked) != 1 || len(h.did("click")) != 0 {
		t.Fatal(report)
	}
}
