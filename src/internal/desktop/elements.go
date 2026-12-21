//go:build darwin

package desktop

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"toolazy/src/internal/mac"
	"toolazy/src/internal/phrase"
)

// Element is one thing in an app's interface, as the model sees it.
type Element struct {
	ID      int
	Role    string
	Label   string
	Value   string
	Frame   mac.Rect // only the visible part
	Enabled bool
	Focused bool
	// said is a control's own label when it was listed. Apps reuse elements for
	// other content, so it has to still say this when it's used.
	said string
}

// String is the element's line in the list, without its position.
func (e Element) String() string {
	text := fmt.Sprintf("[%d] %s", e.ID, strings.TrimPrefix(e.Role, "AX"))
	if e.Label != "" {
		text += " " + strconv.Quote(e.Label) // quoted so a label can't pose as more of the list
	}
	if e.Value != "" {
		text += " = " + strconv.Quote(e.Value)
	}
	if e.Focused {
		text += " (focused)"
	}
	if !e.Enabled {
		text += " (disabled)"
	}
	return text
}

const (
	roleText     = "AXStaticText"
	roleImage    = "AXImage"
	maxElements  = 350
	maxDepth     = 60
	readDeadline = time.Second
)

var (
	// controlRoles do something when clicked. Keep in step with tl_controls in ax.m.
	controlRoles = map[string]bool{
		"AXButton": true, "AXMenuItem": true, "AXMenuBarItem": true, "AXLink": true, "AXPopUpButton": true,
		"AXMenuButton": true, "AXCheckBox": true, "AXRadioButton": true, "AXDisclosureTriangle": true,
	}
	// otherRoles are also worth listing.
	otherRoles = map[string]bool{
		"AXTextField": true, "AXTextArea": true, "AXComboBox": true, "AXSlider": true, "AXIncrementor": true,
		"AXColorWell": true, roleText: true, "AXHeading": true, "AXRow": true, roleImage: true, "AXTab": true,
	}
)

// absorbsText is for containers that read better as one line than as a
// container plus its separate texts.
func absorbsText(role string) bool {
	return controlRoles[role] || role == "AXRow" || role == "AXHeading" || role == "AXTab"
}

// idTable maps elements to their numbers. It owns a reference to each.
type idTable map[uintptr][]idEntry

type idEntry struct {
	ref mac.Ref
	id  int
}

func (t idTable) find(ref mac.Ref) (int, bool) {
	for _, entry := range t[ref.Hash()] {
		if entry.ref.Same(ref) {
			return entry.id, true
		}
	}
	return 0, false
}

func (t idTable) add(ref mac.Ref, id int) {
	hash := ref.Hash()
	t[hash] = append(t[hash], idEntry{ref.Retain(), id})
}

func (t idTable) release() {
	for _, entries := range t {
		for _, entry := range entries {
			entry.ref.Release()
		}
	}
}

// elementReader turns an app's interface into a flat, numbered list. This is
// what lets a model without vision use the computer, and it spares every model
// from guessing pixel coordinates.
type elementReader struct {
	// refs are the elements behind the numbers of the latest read, borrowed from ids.
	refs          map[int]mac.Ref
	rows          map[int]rowTarget
	webID, webPID int
	webWindow     uintptr
	currentRows   map[int]rowTarget
	// truncated is whether the latest read left something out.
	truncated bool

	// An element keeps its number for as long as it stays on screen. Numbers are
	// never reused, so a stale one fails instead of hitting something else.
	ids    idTable
	lastID int

	// The read in progress. listed holds the numbers in output.
	seen     idTable
	output   []Element
	listed   map[int]bool
	deadline time.Time
}

// read lists what's visible in an app's front window, menu bar and open menus.
func (r *elementReader) read(pid int, bounds mac.Rect) []Element {
	r.seen, r.output, r.listed, r.truncated, r.deadline = idTable{}, nil, nil, false, time.Now().Add(readDeadline)

	r.currentRows = make(map[int]rowTarget)
	r.webID, r.webPID = 0, pid
	root := mac.AppElement(pid)
	defer root.Release()
	root.EnableManualAccessibility()

	if window := root.FocusedWindow(); window != 0 {
		r.webWindow = window.Hash()
		visitElements(r, r.number, window, bounds, 0, nil)
		window.Release()
	} else {
		windows := root.Windows()
		if windows.Len() > 0 {
			r.webWindow = windows.At(0).Hash()
			visitElements(r, r.number, windows.At(0), bounds, 0, nil)
		}
		windows.Release()
	}
	children := root.Children()
	for index := range children.Len() {
		if child := children.At(index); child.Info().Role != "AXWindow" {
			visitElements(r, r.number, child, bounds, 0, nil) // menu bar and open menus
		}
	}
	children.Release()

	r.refreshRowIDs()
	r.ids.release()
	r.ids = r.seen
	r.refs = map[int]mac.Ref{}
	for _, entries := range r.ids {
		for _, entry := range entries {
			r.refs[entry.id] = entry.ref
		}
	}
	// Use the retained reference, even when two paths through the tree
	// returned different handles to the same AX object.
	for _, target := range r.rows {
		target.row.root = r.refs[target.row.rootID]
	}
	return r.output
}

// number gives an element the number it had before, or a new one.
func (r *elementReader) number(ref mac.Ref) int {
	if id, ok := r.seen.find(ref); ok {
		return id
	}
	id, ok := r.ids.find(ref)
	if !ok {
		r.lastID++
		id = r.lastID
	}
	r.seen.add(ref, id)
	return id
}

func visitElements[T axTree[T]](r *elementReader, number func(T) int, ref T, clip mac.Rect, depth int, row *rowSnapshot) {
	if depth >= maxDepth || len(r.output) >= maxElements || time.Now().After(r.deadline) {
		r.truncated = true
		if row != nil {
			row.incomplete = true
		}
		return
	}
	info, children := ref.InfoAndChildren()
	defer children.Release()
	if depth == 0 && info.Role == "" {
		r.truncated = true // a window that didn't answer
	}

	visible := info.Frame.Intersection(clip)
	hasSize := info.Frame.W > 1 && info.Frame.H > 1
	if hasSize && visible.Empty() {
		if row == nil {
			return
		}
		// Keep reading cell content for identity, without listing hidden descendants.
		clip = mac.Rect{}
	}
	listed := hasSize && !visible.Empty() && (controlRoles[info.Role] || otherRoles[info.Role])
	id := 0
	if listed {
		id = number(ref)
		// Chromium reaches some elements by several paths. They'd be listed again
		// with the same number, and what's inside them was read the first time.
		if r.listed[id] {
			return
		}
		if r.listed == nil {
			r.listed = map[int]bool{}
		}
		r.listed[id] = true
	}
	if row == nil && info.Role == "AXRow" {
		// Retain even a frameless row containing visible cells.
		row = &rowSnapshot{rootID: number(ref)}
	}
	var target rowTarget
	if row != nil {
		target = rowTarget{row, len(row.parts)}
		row.parts = append(row.parts, partOfRow(info, children.Len()))
	}
	if info.Role == "AXWebArea" && r.webID == 0 {
		r.webID = number(ref)
	}
	start := len(r.output)
	if listed {
		if row != nil {
			r.currentRows[id] = target
		}
		r.output = append(r.output, newElement(id, info, visible))
	}

	// Closed menus still report all of their items; only open ones are on screen.
	if info.Role == "AXMenuBarItem" && !info.Selected {
		return
	}
	if info.Role == "AXScrollArea" && hasSize {
		clip = visible
	}
	for index := range children.Len() {
		if row != nil && row.incomplete {
			break
		}
		visitElements(r, number, children.At(index), clip, depth+1, row)
	}
	if listed {
		r.output = append(r.output[:start], tidy(r.output[start], r.output[start+1:])...)
	}
}

func newElement(id int, info mac.Info, visible mac.Rect) Element {
	limit := 200
	if info.Role == "AXTextArea" {
		limit = 2000
	}
	label, value := phrase.OneLine(info.Label), phrase.Clipped(phrase.OneLine(info.Value), limit)
	if info.Role == roleText {
		if value != "" {
			label = value
		}
		value = ""
	}
	said := ""
	if controlRoles[info.Role] {
		said = phrase.OneLine(info.Label)
	}
	return Element{
		said: said,
		ID:   id, Role: info.Role, Label: phrase.Clipped(label, 200), Value: value, Frame: visible,
		Enabled: info.Enabled, Focused: info.Focused,
	}
}

// tidy merges an element with what was found inside it, dropping the noise.
func tidy(element Element, inner []Element) []Element {
	var kept []Element
	if absorbsText(element.Role) {
		var texts []string
		for _, item := range inner {
			if item.Role == roleText {
				texts = append(texts, item.Label)
			} else {
				kept = append(kept, item)
			}
		}
		if element.Label == "" {
			element.Label = phrase.Clipped(strings.Join(texts, " | "), 300)
		}
	} else {
		kept = append(kept, inner...)
	}
	// An image or text with nothing to say is noise.
	if element.Label == "" && (element.Role == roleText || element.Role == roleImage) {
		return kept
	}
	return append([]Element{element}, kept...)
}
