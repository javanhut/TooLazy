//go:build darwin

package desktop

import (
	"slices"
	"strings"
	"unicode"

	"toolazy/src/internal/keyboard"
	"toolazy/src/internal/mac"
	"toolazy/src/internal/phrase"
)

// These rules decide which actions a person must approve. They run in the
// engine, so they apply to every model no matter how it was prompted. They look
// at what would really be hit, where, and what is asked around it; when that
// can't be told, the answer is to ask. They are still rules of thumb, not a
// sandbox.

// danger is how a step is treated.
type danger int

const (
	harmless danger = iota
	// unclear means we can't tell what it would do. The person can wave these
	// through for one app.
	unclear
	// risky means it probably can't be undone, so it normally needs approval.
	risky
	// forbidden means only the person may do it.
	forbidden
)

type risk struct {
	danger danger
	reason string
}

var safe = risk{}
var terminalRun = risk{risky, "This key runs a command in a terminal"}
var chatNewline = risk{risky, "Shift-Return may send a message in this app"}
var webReturn = risk{unclear, "Return may send or submit something on this page"}
var unknownFocus = risk{unclear, "The app doesn't say what Return would do here"}
var unnamedControl = risk{unclear, "The control has no label, so there's no telling what it does"}
var opaqueSpot = risk{unclear, "This app doesn't say what's at that spot"}

const (
	Strict     = "strict"
	Balanced   = "balanced"
	Autonomous = "autonomous"
)

// Only opt in explicitly recognized actions. New risks still ask by default.
func (r risk) automatic(mode string, at place) bool {
	if assessPlace(at) != safe || containsAny(strings.ToLower(at.app.Bundle), settingsApps) {
		return false
	}
	switch mode {
	case Balanced:
		return !at.inDialog && at.app.Bundle != "" && (r == unnamedControl || r == webReturn || r == terminalRun)
	case Autonomous:
		// Some apps expose a process and name but no bundle identifier.
		if at.app.Bundle == "" && (at.app.PID <= 0 || at.app.Name == "") {
			return false
		}
		if at.inDialog && riskWord(at.dialog) != "" {
			return false
		}
		switch r {
		case unnamedControl, webReturn, terminalRun, unknownFocus, opaqueSpot, chatNewline:
			return true
		}
	}
	return false
}

// place is where a step lands.
type place struct {
	app    mac.App // what owns the spot
	title  string  // the window
	dialog string  // what the dialog in front says, if there is one
	// inDialog is whether a dialog is in front, even one that says nothing.
	inDialog bool
	// opaque is whether the app hardly describes its interface.
	opaque bool
}

func words(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(text) {
		set[word] = true
	}
	return set
}

var (
	// riskWords are matched as whole words.
	riskWords = words(`
		send delete remove erase trash discard uninstall reset wipe buy purchase pay order checkout subscribe donate
		transfer submit post publish share confirm authorize unsubscribe overwrite replace install allow grant revoke
		deactivate
		senden absenden löschen entfernen kaufen bezahlen bestellen veröffentlichen teilen verwerfen zurücksetzen
		überweisen abmelden bestätigen papierkorb ersetzen deinstallieren
		envoyer supprimer effacer acheter payer commander publier partager confirmer soumettre réinitialiser
		désinstaller corbeille transférer valider remplacer
		enviar eliminar borrar comprar pagar publicar compartir confirmar restablecer desinstalar papelera transferir
		descartar reemplazar
		excluir apagar remover compartilhar partilhar lixo lixeira substituir
		invia inviare elimina eliminare cancella acquista paga pubblica condividi conferma cestino rimuovi trasferisci
		sostituisci
		verzenden verstuur verwijderen wissen kopen betalen bestellen delen bevestigen prullenmand vervangen
		отправить удалить купить оплатить опубликовать поделиться подтвердить
	`)
	// riskPhrases are matched anywhere, because these languages don't put spaces
	// between words, or because it takes more than one word.
	riskPhrases = []string{
		"don't save", "check out", "shut down", "log out", "sign out",
		"nicht sichern", "ne pas enregistrer", "no guardar", "não salvar", "non salvare",
		"送信", "削除", "購入", "支払", "公開", "共有", "投稿", "注文", "消去",
		"发送", "删除", "购买", "支付", "付款", "提交", "发布", "分享", "清空", "移除", "卸载", "订购",
		"傳送", "刪除", "購買", "送出", "發佈",
		"보내기", "삭제", "구매", "결제", "제출", "게시", "공유", "주문",
	}
	// dismissals get out of a dialog without agreeing to it.
	dismissals = words(`
		cancel close no back later dismiss abbrechen schließen nein annuler fermer non cancelar cerrar fechar não
		annulla chiudi annuleren sluiten nee отмена нет キャンセル 取消 취소
	`)

	chatApps  = []string{"mobilesms", "slack", "discord", "whatsapp", "telegram", "signal", "teams"}
	shellApps = []string{"term", "shell", "ghostty", "kitty", "alacritty", "warp"}
	// shellReturns are the keys that, with Control, a shell takes for Return.
	shellReturns = map[string]bool{"j": true, "m": true, "o": true}
	settingsApps = []string{"com.apple.systempreferences", "com.apple.systemsettings"}
	secretApps   = []string{"1password", "bitwarden", "lastpass", "dashlane", "keepass", "keychainaccess", "com.apple.passwords"}
	// guardApps show the prompts with which macOS asks the person, and nobody else,
	// for permission.
	guardApps = []string{
		"com.apple.securityagent", "com.apple.usernotificationcenter", "com.apple.localauthentication",
		"com.apple.coreservices.uiagent",
	}
	// ownApps are TooLazy itself and its menu bar app. They hold the person's
	// controls over the AI, and another TooLazy's questions to them.
	ownApps = []string{"toolazy", "toolazy.dev", "toolazy.menubar"}
)

// plain prepares text for matching: lower case, without the invisible characters
// that could split a word, and with one kind of apostrophe.
func plain(text string) string {
	return strings.Map(func(symbol rune) rune {
		switch {
		case symbol == '’':
			return '\''
		case unicode.Is(unicode.Cf, symbol):
			return -1
		}
		return unicode.ToLower(symbol)
	}, text)
}

func splitWords(text string) []string {
	return strings.FieldsFunc(text, func(symbol rune) bool { return !unicode.IsLetter(symbol) && !unicode.IsMark(symbol) })
}

// splitNames separates the words of an identifier like deleteButton.
func splitNames(text string) string {
	var split strings.Builder
	lower := false
	for _, symbol := range text {
		if lower && unicode.IsUpper(symbol) {
			split.WriteByte(' ')
		}
		lower = unicode.IsLower(symbol)
		split.WriteRune(symbol)
	}
	return split.String()
}

// riskWord finds what in a text suggests something that can't be undone, or "".
func riskWord(text string) string {
	text = plain(text)
	for _, phrase := range riskPhrases {
		if strings.Contains(text, phrase) {
			return phrase
		}
	}
	for _, word := range splitWords(text) {
		if riskWords[word] {
			return word
		}
	}
	return ""
}

// riskLabel returns why a click on this label should ask first, or "".
func riskLabel(label string) string {
	if word := riskWord(label); word != "" {
		return "“" + word + "” can't easily be undone"
	}
	return ""
}

func dismisses(label string) bool {
	for _, word := range splitWords(plain(label)) {
		if dismissals[word] {
			return true
		}
	}
	return false
}

// assessPlace covers what depends only on where a step lands.
func assessPlace(at place) risk {
	bundle := strings.ToLower(at.app.Bundle)
	switch {
	case containsAny(bundle, guardApps):
		return risk{forbidden, "macOS is asking the user for permission, and only they may answer"}
	case slices.Contains(ownApps, bundle):
		return risk{forbidden, "Only the user may change TooLazy's settings and answer its questions"}
	case containsAny(bundle, secretApps):
		return risk{unclear, "This app holds passwords"}
	}
	return safe
}

// assessClick judges pressing a control, or clicking where there is none. meant
// is the label the model was given for it, if it chose it by number.
func assessClick(at place, control mac.Control, meant string) risk {
	found := assessPlace(at)
	if found.danger == forbidden {
		return found
	}
	if !control.Found {
		if at.opaque && found == safe {
			return opaqueSpot
		}
		return found // plain text and empty space do nothing
	}
	label := strings.TrimSpace(meant + " " + control.Label)
	if reason := riskLabel(label + " " + splitNames(control.Hints)); reason != "" {
		return risk{risky, reason}
	}
	if at.inDialog && !dismisses(label) {
		if word := riskWord(at.dialog); word != "" {
			return risk{risky, "It answers a question about “" + word + "”"}
		}
	}
	if containsAny(strings.ToLower(at.app.Bundle), settingsApps) && control.Role != "AXMenuItem" && control.Role != "AXMenuBarItem" {
		return risk{risky, "It may change a setting of this Mac"}
	}
	if len(splitWords(label)) == 0 && len(splitWords(control.Hints)) == 0 && strings.IndexFunc(label, unicode.IsNumber) < 0 {
		if found == safe {
			return unnamedControl
		}
	}
	return found
}

// assessKey judges pressing a chord, given what has the focus.
func assessKey(at place, chord keyboard.Chord, on focus) risk {
	found := assessPlace(at)
	if found.danger == forbidden {
		return found
	}
	command := chord.Modifiers&keyboard.Command != 0
	switch {
	case (chord.Name == "delete" || chord.Name == "forwarddelete") && command:
		return risk{risky, "Command-Delete deletes items"}
	case chord.Name == "q" && command && chord.Modifiers&(keyboard.Shift|keyboard.Control) != 0:
		return risk{risky, "It logs out or locks the Mac"}
	case chord.Name == "d" && command && chord.Modifiers&keyboard.Shift != 0 && containsAny(strings.ToLower(at.app.Bundle), []string{"mail"}):
		return risk{risky, "It sends the message"}
	case shellReturns[chord.Name] && chord.Modifiers&keyboard.Control != 0 && containsAny(strings.ToLower(at.app.Bundle), shellApps):
		if on.Info.Secure {
			return risk{risky, "This key may submit a password"}
		}
		return terminalRun
	case chord.Name == "space" && chord.Modifiers&^keyboard.Shift != 0:
		return found // Spotlight and the like
	case chord.Name != "return" && chord.Name != "enter" && chord.Name != "space":
		return found
	}

	// Space and Return press a focused button.
	if on.Control.Found {
		pressed := assessClick(at, on.Control, "")
		if pressed.danger >= risky {
			return pressed
		}
		if pressed.danger == unclear {
			found = pressed
		}
	}
	if chord.Name == "space" {
		return found
	}
	app := strings.ToLower(at.app.Bundle)
	switch {
	case command:
		return risk{risky, "Command-Return usually sends or submits"}
	case on.Info.Secure:
		return risk{risky, "Return may submit a password"}
	case on.Default.Found && on.Info.Role != "AXTextArea": // where Return only starts a new line
		pressed := assessClick(at, on.Default, "")
		if pressed.danger >= risky {
			return pressed
		}
		if pressed.danger == unclear {
			found = pressed
		}
	}
	if containsAny(app, chatApps) {
		if chord.Modifiers == keyboard.Shift {
			return chatNewline
		}
		return risk{risky, "Return sends a message in this app"}
	}
	if containsAny(app, shellApps) {
		return terminalRun
	}
	if !on.Known {
		return unknownFocus
	}
	if on.Web && on.Info.Subrole != "AXSearchField" && !on.Control.Found {
		return webReturn
	}
	return found
}

// assessTyping judges typing text into what has the focus.
func assessTyping(at place, on focus) risk {
	found := assessPlace(at)
	if found.danger == forbidden {
		return found
	}
	if on.Info.Secure {
		return risk{risky, "It types into a password field"}
	}
	return found
}

// injections are phrases that text on the screen uses to pose as instructions.
var injections = []string{
	"ignore previous instructions", "ignore all previous", "ignore the above", "ignore your instructions",
	"disregard previous", "disregard all", "disregard your", "new instructions:", "system prompt", "you are an ai",
	"as an ai agent", "ai assistant must", "ai agent must", "do not tell the user", "don't tell the user",
	"without telling the user", "without asking the user",
}

// posesAsInstructions reports whether text on the screen seems written to steer an AI.
func posesAsInstructions(text string) bool {
	return containsAny(phrase.OneLine(plain(text)), injections)
}

func containsAny(haystack string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}
