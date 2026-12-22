package main

import (
	"strings"
	"unsafe"
)

// passed provides NUL-terminated buffers for the host call.
func passed(texts ...string) (copies []*byte) {
	for _, text := range texts {
		copies = append(copies, terminated(text))
	}
	return copies

}

func taken(text *byte) string {
	if text == nil {
		return ""
	}
	defer freeHost(unsafe.Pointer(text))
	return fromHost(text)
}

// askFor has the person type or pick a text. It's "" if they'd rather not.
func askFor(title, detail string, suggestions []string, first, button string) string {
	text := passed(title, detail, strings.Join(suggestions, "\n"), first, button)

	return taken(nativeAsk(text[0], text[1], text[2], text[3], text[4]))
}

// askForSecret has the person enter a text without showing it. It's "" if they'd
// rather not.
func askForSecret(title, detail, button string) string {
	text := passed(title, detail, button)

	return taken(nativeAskSecret(text[0], text[1], text[2]))
}

func confirm(title, detail, button string) bool {
	text := passed(title, detail, button)

	return nativeConfirm(text[0], text[1], text[2]) != 0
}

func tell(title, detail string) {
	text := passed(title, detail)

	nativeTell(text[0], text[1])
}

func runningApps() []string { return strings.Split(taken(nativeRunningApps()), "\n") }

func allowEditing() { nativeEditMenu() }

// codeWindow is the window for a pairing code.
type codeWindow struct{}

func (codeWindow) show(title, detail string, rgba []byte, side int) {
	text := passed(title, detail)

	nativeCodeShow(text[0], text[1], &rgba[0], int32(side))
}

func (codeWindow) open() bool { return nativeCodeOpen() != 0 }

func (codeWindow) close() { nativeCodeClose() }
