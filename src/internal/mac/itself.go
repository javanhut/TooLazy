package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"
)

// restarted holds the process that BecomeItself restarted. Restarting keeps the
// number, so a toolazy started by another one can't mistake it for its own.
const restarted = "TOOLAZY_RESTARTED"

// Itself is whether macOS gives permissions to TooLazy, and not to the app that
// started it.
func Itself() bool { return os.Getenv(restarted) == strconv.Itoa(os.Getpid()) }

// BecomeItself starts this process over so that macOS sees TooLazy as its own app.
// That takes the installed app: a plain binary has no identity that lasts, so it
// goes on with the permissions of the app that started it. So does this if it
// fails. Call it first of all, because nothing done before survives.
func BecomeItself() {
	if Itself() {
		return
	}
	path, err := os.Executable()
	if err != nil {
		return
	}
	if path, err = filepath.EvalSymlinks(path); err != nil || !insideApp(path) {
		return
	}
	if os.Setenv(restarted, strconv.Itoa(os.Getpid())) != nil {
		return
	}
	arguments := make([]*C.char, 0, len(os.Args)+1)
	for _, argument := range append([]string{path}, os.Args[1:]...) {
		arguments = append(arguments, C.CString(argument))
	}
	C.tl_restart(arguments[0], &append(arguments, nil)[0])
	// Still here, so it didn't work.
	os.Unsetenv(restarted)
	for _, argument := range arguments {
		C.free(unsafe.Pointer(argument))
	}
}

func insideApp(path string) bool {
	return strings.HasSuffix(filepath.Dir(path), ".app/Contents/MacOS")
}
