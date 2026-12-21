//go:build darwin

package desktop

import (
	"testing"

	"toolazy/src/internal/keyboard"
	"toolazy/src/internal/mac"
)

func button(label string) mac.Control {
	return mac.Control{Found: true, Role: "AXButton", Label: label}
}

func TestRiskLabelInOtherLanguages(t *testing.T) {
	for _, label := range []string{"Löschen", "Envoyer", "Eliminar", "Excluir", "Elimina", "Verwijderen", "Удалить", "削除", "发送消息", "삭제", "De\u200blete", "Don't Save"} {
		if riskLabel(label) == "" {
			t.Errorf("%q should ask", label)
		}
	}
	for _, label := range []string{"Öffnen", "Annuler", "キャンセル", "Format", "打开"} {
		if reason := riskLabel(label); reason != "" {
			t.Errorf("%q shouldn't ask: %s", label, reason)
		}
	}
}

func TestAssessClick(t *testing.T) {
	in := func(bundle string) place { return place{app: mac.App{Bundle: bundle}} }
	dialog := place{dialog: "Are you sure you want to delete “Taxes”?", inDialog: true}
	icon := func(hints string) mac.Control { return mac.Control{Found: true, Role: "AXButton", Hints: hints} }
	for name, test := range map[string]struct {
		at      place
		control mac.Control
		meant   string
		want    danger
	}{
		"plain":                      {place{}, button("Open"), "", harmless},
		"number":                     {place{}, button("7"), "", harmless},
		"nothing there":              {place{}, mac.Control{}, "", harmless},
		"nothing there, opaque app":  {place{opaque: true}, mac.Control{}, "", unclear},
		"labelled control in opaque": {place{opaque: true}, button("Open"), "", harmless},
		"risky by what's really hit": {place{}, button("Delete"), "Open", risky},
		"icon with a telling name":   {place{}, icon("trashButton"), "", risky},
		"icon with a harmless name":  {place{}, icon("zoomIn"), "", harmless},
		"icon that says nothing":     {place{}, icon(""), "", unclear},
		"icon with a number only":    {place{}, icon("_:12"), "", unclear},
		"OK to deleting":             {dialog, button("OK"), "", risky},
		"Cancel deleting":            {dialog, button("Cancel"), "", harmless},
		"OK to something harmless":   {place{dialog: "Find what?", inDialog: true}, button("OK"), "", harmless},
		"a switch in settings":       {in("com.apple.systempreferences"), mac.Control{Found: true, Role: "AXCheckBox", Label: "Wi-Fi"}, "", risky},
		"a password manager":         {in("com.1password.1password"), button("Open"), "", unclear},
		"a macOS permission prompt":  {in("com.apple.UserNotificationCenter"), button("OK"), "", forbidden},
		"its empty part":             {in("com.apple.SecurityAgent"), mac.Control{}, "", forbidden},
	} {
		if got := assessClick(test.at, test.control, test.meant); got.danger != test.want {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestAssessKey(t *testing.T) {
	editor, text := "com.apple.TextEdit", focus{Known: true, Info: mac.Info{Role: "AXTextField"}}
	with := func(change func(*focus)) focus { on := text; change(&on); return on }
	pressing := func(label string) focus { return with(func(f *focus) { f.Control = button(label) }) }
	defaulting := func(label string) focus { return with(func(f *focus) { f.Default = button(label) }) }
	for _, test := range []struct {
		keys, bundle string
		on           focus
		want         danger
	}{
		{"return", editor, text, harmless},
		{"delete", editor, text, harmless},
		{"cmd+q", editor, text, harmless},
		{"cmd+space", editor, pressing("Send"), harmless},
		{"cmd+backspace", editor, text, risky},
		{"cmd+shift+q", editor, text, risky},
		{"cmd+return", editor, text, risky},
		{"cmd+shift+d", "com.apple.mail", text, risky},
		{"return", "com.apple.Terminal", text, risky},
		{"enter", "com.apple.MobileSMS", text, risky},
		{"ctrl+m", "com.apple.Terminal", text, risky},
		{"ctrl+j", "com.googlecode.iterm2", text, risky},
		{"ctrl+o", "com.mitchellh.ghostty", text, risky},
		{"ctrl+c", "com.apple.Terminal", text, harmless},
		{"cmd+o", "com.apple.Terminal", text, harmless},
		{"ctrl+o", editor, text, harmless},
		{"return", editor, defaulting("Delete"), risky},
		{"return", editor, defaulting(""), unclear},
		{"return", editor, with(func(f *focus) { f.Default = button("Delete"); f.Info.Role = "AXTextArea" }), harmless},
		{"space", editor, pressing("Send"), risky},
		{"space", editor, defaulting("Delete"), harmless},
		{"return", editor, focus{}, unclear},
		{"return", "com.apple.Safari", with(func(f *focus) { f.Web = true }), unclear},
		{"return", "com.apple.Safari", with(func(f *focus) { f.Web = true; f.Info.Subrole = "AXSearchField" }), harmless},
		{"tab", "com.apple.SecurityAgent", text, forbidden},
	} {
		chord, err := keyboard.Parse(test.keys)
		if err != nil {
			t.Fatal(err)
		}
		if got := assessKey(place{app: mac.App{Bundle: test.bundle}}, chord, test.on); got.danger != test.want {
			t.Errorf("%s in %s: got %+v", test.keys, test.bundle, got)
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
