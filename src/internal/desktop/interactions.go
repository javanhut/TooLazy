//go:build darwin

package desktop

import (
	"slices"
	"time"

	"toolazy/src/internal/mac"
)

// A table may recycle an entire subtree, including identically labelled
// buttons. Remember what we read before tidy merges cells or clips labels.
type rowPart struct {
	role, subrole, label, value string
	children                    int
}

func partOfRow(info mac.Info, count int) rowPart {
	return rowPart{info.Role, info.Subrole, info.Label, info.Value, count}
}

type rowSnapshot struct {
	rootID     int
	root       mac.Ref   // borrowed from the numbered references
	parts      []rowPart // preorder, including unlisted cell wrappers
	incomplete bool
}

type rowTarget struct {
	row   *rowSnapshot
	index int
}

func (a rowTarget) same(b rowTarget) bool {
	if a.row == nil || b.row == nil {
		return a.row == b.row
	}
	return !a.row.incomplete && !b.row.incomplete && a.index == b.index && a.row.rootID == b.row.rootID &&
		slices.Equal(a.row.parts, b.row.parts)
}

// AX arrays own their children. Keep each array alive while descending.
type axTree[T any] interface {
	InfoAndChildren() (mac.Info, T)
	Len() int
	At(int) T
	Release()
	Same(T) bool
	Retain() T
}

func matchesRow[T axTree[T]](root, target T, expected rowTarget) bool {
	if expected.row.incomplete {
		return false
	}
	parts := expected.row.parts
	next := 0
	deadline := time.Now().Add(readDeadline)
	var check func(T) bool
	check = func(ref T) bool {
		if next >= len(parts) || time.Now().After(deadline) {
			return false
		}
		if next == expected.index && !ref.Same(target) {
			return false
		}
		info, children := ref.InfoAndChildren()
		defer children.Release()
		if info.Role == "" || partOfRow(info, children.Len()) != parts[next] {
			return false
		}
		next++
		for i := range children.Len() {
			if !check(children.At(i)) {
				return false
			}
		}
		return true
	}
	return check(root) && next == len(parts) && next > expected.index
}

func (t rowTarget) valid(ref mac.Ref) bool {
	return t.row == nil || matchesRow(t.row.root, ref, t)
}

func pageDialog(info mac.Info) bool {
	switch info.Subrole {
	case "AXDialog", "AXAlertDialog", "AXApplicationDialog", "AXApplicationAlertDialog":
		return true
	}
	return info.Role == "AXDialog" || info.Role == "AXAlertDialog"
}

// A page can open a dialog without moving keyboard focus. Search the most
// recently listed web area, newest siblings first, with a per-step budget.
func findPageDialog[T axTree[T]](root T, window mac.Rect) (T, bool) {
	var none T
	budget := 128
	deadline := time.Now().Add(60 * time.Millisecond)
	var search func(T, int) (T, bool)
	search = func(ref T, depth int) (T, bool) {
		budget--
		info, children := ref.InfoAndChildren()
		defer children.Release()
		if !window.Empty() && !info.Frame.Empty() && info.Frame.Intersection(window).Empty() {
			return none, false
		}
		if pageDialog(info) && !info.Frame.Empty() {
			return ref.Retain(), true
		}
		if depth < maxDepth {
			for i := children.Len() - 1; i >= 0 && budget > 0 && time.Now().Before(deadline); i-- {
				if dialog, ok := search(children.At(i), depth+1); ok {
					return dialog, true
				}
			}
		}
		return none, false
	}
	return search(root, 0)
}

// A fresh look (including a wait for text) must not silently rebind an
// earlier step's number to new content.
func (r *elementReader) refreshRowIDs() {
	renamed := make(map[int]int)
	for _, entries := range r.seen {
		for i, entry := range entries {
			old, now := r.rows[entry.id], r.currentRows[entry.id]
			if r.refs[entry.id] == 0 || old.same(now) {
				continue
			}
			r.lastID++
			entries[i].id = r.lastID
			renamed[entry.id] = r.lastID
			delete(r.currentRows, entry.id)
			if now.row != nil {
				r.currentRows[r.lastID] = now
			}
		}
	}
	for i, e := range r.output {
		if id, ok := renamed[e.ID]; ok {
			r.output[i].ID = id
		}
	}
	for _, target := range r.currentRows {
		if id, ok := renamed[target.row.rootID]; ok {
			target.row.rootID = id
		}
	}
	if id, ok := renamed[r.webID]; ok {
		r.webID = id
	}
	r.rows = r.currentRows
}

// Follow focus first so a dialog deep in a long document wins over other
// dialogs and doesn't depend on the traversal budget.
func focusedDialog[T interface {
	comparable
	Info() mac.Info
	Retain() T
	Release()
	Parent() T
}](element T) T {
	var none T
	current := element.Retain()
	for depth := 0; current != none && depth < maxDepth; depth++ {
		info := current.Info()
		if pageDialog(info) {
			return current
		}
		if info.Role == "AXWindow" || info.Role == "AXApplication" {
			break
		}
		parent := current.Parent()
		current.Release()
		current = parent
	}
	if current != none {
		current.Release()
	}
	return none
}
