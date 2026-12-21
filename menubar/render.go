package main

import (
	"sync"

	"fyne.io/systray"
)

// line is a line that's in the menu. Lines are reused, because systray only adds
// them at the end, and so an open menu stays put.
type line struct {
	item *systray.MenuItem
	last entry
	gone bool // hidden, as there's nothing to show in it
	sub  []*line

	mu     sync.Mutex
	choose func()
}

// screen is the menu as it's shown.
type screen struct {
	lines []*line
	do    chan<- func() // gets what the person chose
}

// show changes the menu into these entries.
func (s *screen) show(entries []entry) {
	if !s.fits(entries) {
		systray.ResetMenu()
		s.lines = nil
		for _, one := range entries {
			if one.separator {
				systray.AddSeparator()
				s.lines = append(s.lines, &line{last: one})
			} else {
				s.lines = append(s.lines, s.add(nil, one))
			}
		}
	}
	for index, one := range entries {
		if !one.separator {
			s.update(s.lines[index], one)
		}
	}
}

// fits is whether the menu has a line of the right sort for every entry.
func (s *screen) fits(entries []entry) bool {
	if len(entries) != len(s.lines) {
		return false
	}
	for index, one := range entries {
		if last := s.lines[index].last; one.separator != last.separator || (one.sub == nil) != (last.sub == nil) {
			return false
		}
	}
	return true
}

func (s *screen) add(parent *line, one entry) *line {
	added := &line{last: one}
	if parent == nil {
		added.item = systray.AddMenuItem(one.title, "")
	} else {
		added.item = parent.item.AddSubMenuItem(one.title, "")
	}
	added.last.checked, added.last.disabled = false, false // as systray makes them
	go func() {
		for range added.item.ClickedCh {
			added.mu.Lock()
			chosen := added.choose
			added.mu.Unlock()
			if chosen != nil {
				s.do <- chosen
			}
		}
	}()
	return added
}

func (s *screen) update(at *line, one entry) {
	at.mu.Lock()
	at.choose = one.choose
	at.mu.Unlock()
	if at.gone {
		at.item.Show()
		at.gone = false
	}
	if one.title != at.last.title {
		at.item.SetTitle(one.title)
	}
	if one.checked != at.last.checked {
		if one.checked {
			at.item.Check()
		} else {
			at.item.Uncheck()
		}
	}
	if one.disabled != at.last.disabled {
		if one.disabled {
			at.item.Disable()
		} else {
			at.item.Enable()
		}
	}
	at.last = one
	for index, child := range one.sub {
		if index == len(at.sub) {
			at.sub = append(at.sub, s.add(at, child))
		}
		s.update(at.sub[index], child)
	}
	for _, surplus := range at.sub[len(one.sub):] {
		if !surplus.gone {
			surplus.item.Hide()
			surplus.gone = true
		}
	}
}
