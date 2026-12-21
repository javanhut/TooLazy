//go:build darwin

package mac

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// restarted holds the process that BecomeItself restarted. Restarting keeps the
// number, so a toolazy started by another one can't mistake it for its own.
const restarted = "TOOLAZY_RESTARTED"

// Itself is whether macOS gives permissions to TooLazy, and not to the app that
// started it.
func Itself() bool { return Opened() || os.Getenv(restarted) == strconv.Itoa(os.Getpid()) }

// BecomeItself starts this process over so that macOS sees TooLazy as its own app.
// That takes the installed app: a plain binary has no identity that lasts, so it
// goes on with the permissions of the app that started it. So does this if it
// fails. Call it first of all, because nothing done before survives.
//
// An app the person opened already is itself, and must not start over: macOS then
// no longer takes it for the app it opened, and keeps it out of the menu bar.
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
	arguments := make([]*byte, 0, len(os.Args)+1)
	for _, argument := range append([]string{path}, os.Args[1:]...) {
		arguments = append(arguments, terminated(argument))
	}
	nativeRestart(arguments[0], &append(arguments, nil)[0])
	// Still here, so it didn't work.
	os.Unsetenv(restarted)

}

// Opened is whether the person opened the app itself, as from Finder or Spotlight,
// instead of running a command. There's no terminal then to read from or write to.
func Opened() bool {
	path, err := os.Executable()
	return err == nil && len(os.Args) == 1 && os.Getppid() == 1 && insideApp(path)
}

func insideApp(path string) bool {
	return strings.HasSuffix(filepath.Dir(path), ".app/Contents/MacOS")
}
