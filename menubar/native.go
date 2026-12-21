package main

// #cgo LDFLAGS: -framework AppKit
// #include <stdlib.h>
// #include "native.h"
import "C"

import (
	"strings"
	"unsafe"
)

// passed gives C copies of some texts, and what frees them.
func passed(texts ...string) (copies []*C.char, free func()) {
	for _, text := range texts {
		copies = append(copies, C.CString(text))
	}
	return copies, func() {
		for _, each := range copies {
			C.free(unsafe.Pointer(each))
		}
	}
}

func taken(text *C.char) string {
	if text == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(text))
	return C.GoString(text)
}

// askFor has the person type or pick a text. It's "" if they'd rather not.
func askFor(title, detail string, suggestions []string, first, button string) string {
	text, free := passed(title, detail, strings.Join(suggestions, "\n"), first, button)
	defer free()
	return taken(C.tl_ask(text[0], text[1], text[2], text[3], text[4]))
}

// askForSecret has the person enter a text without showing it. It's "" if they'd
// rather not.
func askForSecret(title, detail, button string) string {
	text, free := passed(title, detail, button)
	defer free()
	return taken(C.tl_ask_secret(text[0], text[1], text[2]))
}

func confirm(title, detail, button string) bool {
	text, free := passed(title, detail, button)
	defer free()
	return C.tl_confirm(text[0], text[1], text[2]) != 0
}

func tell(title, detail string) {
	text, free := passed(title, detail)
	defer free()
	C.tl_tell(text[0], text[1])
}

func runningApps() []string { return strings.Split(taken(C.tl_running_apps()), "\n") }

func allowEditing() { C.tl_edit_menu() }
