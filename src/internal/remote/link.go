package remote

import (
	"crypto/subtle"
	"net/url"
	"strings"
	"unicode"

	"toolazy/src/internal/phrase"
)

// pairingLink is what the code on the Mac's screen says: where the Mac is, the
// fingerprint of its key, and a secret that works once. Whoever reads it can only ask to
// be paired, for two minutes.
func pairingLink(address, key, secret, name string) string {
	return "toolazy://pair?" + url.Values{"v": {"1"}, "a": {address}, "k": {key}, "s": {secret}, "n": {name}}.Encode()
}

// same compares without telling how much was right through how long it takes.
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// clean makes a name from outside safe to show: one short line, without characters that
// hide or reorder others.
func clean(name, fallback string) string {
	name = strings.Map(func(symbol rune) rune {
		if unicode.IsSpace(symbol) {
			return ' '
		}
		if !unicode.IsPrint(symbol) || strings.ContainsRune("“”\"", symbol) {
			return -1
		}
		return symbol
	}, name)
	return phrase.OrElse(phrase.Clipped(phrase.OneLine(name), nameMax), fallback)
}
