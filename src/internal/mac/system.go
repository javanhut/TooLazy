package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

import (
	"errors"
	"unsafe"
)

// CanUseAccessibility and CanRecordScreen report the permissions macOS has given
// us, or the app that started us (see Itself).
func CanUseAccessibility() bool { return C.tl_trusted_ax() != 0 }
func CanRecordScreen() bool     { return C.tl_trusted_screen() != 0 }

// RequestAccessibility, RequestScreenRecording and RequestMicrophone
// have macOS ask the person, and return at once. Only they can answer. macOS asks
// about some of these once, and after that only System Settings can change them.
func RequestAccessibility()   { C.tl_request_ax() }
func RequestScreenRecording() { C.tl_request_screen() }
func RequestMicrophone()      { C.tl_request_microphone() }

// Launcher is the app that started us, going by our parent processes. macOS
// attributes our permissions to it, unless Itself. "" if there's none, as over SSH.
func Launcher() string {
	var name [C.TL_VALUE_MAX]C.char
	if C.tl_launcher(&name[0], C.int(len(name))) == 0 {
		return ""
	}
	return C.GoString(&name[0])
}

// Alert shows a message, and waits until the person has read it.
func Alert(text string) {
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	C.tl_alert(cText)
}

// OpenPrivacySettings shows a page of Privacy & Security in System Settings.
func OpenPrivacySettings(page string) {
	cPage := C.CString(page)
	defer C.free(unsafe.Pointer(cPage))
	C.tl_open_privacy(cPage)
}

// ShowDragHelper puts TooLazy's icon beside System Settings, for the person to drag
// into the list there. It takes the installed app, and Run.
func ShowDragHelper(text string) {
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	C.tl_guide_show(cText)
}

// HideDragHelper puts the icon away again.
func HideDragHelper() { C.tl_guide_hide() }

// App is a running app.
type App struct {
	PID    int
	Name   string
	Bundle string // identity, such as com.apple.TextEdit
	Path   string
}

func appFrom(raw *C.tl_app) App {
	return App{int(raw.pid), C.GoString(&raw.name[0]), C.GoString(&raw.bundle[0]), C.GoString(&raw.path[0])}
}

// FrontApp is the app in front, if any.
func FrontApp() (App, bool) {
	var raw C.tl_app
	found := C.tl_app_front(&raw) != 0
	return appFrom(&raw), found
}

// AppByPID is the app a process belongs to.
func AppByPID(pid int) (App, bool) {
	var raw C.tl_app
	found := C.tl_app_pid(C.int(pid), &raw) != 0
	return appFrom(&raw), found
}

// RunningApp finds a running app by name, bundle identity or file name.
func RunningApp(name string) (App, bool) {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	var raw C.tl_app
	found := C.tl_app_named(cName, &raw) != 0
	return appFrom(&raw), found
}

// FindApp finds an installed app's path by name or bundle identity.
func FindApp(name string) (string, bool) {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	var path [C.TL_PATH_MAX]C.char
	found := C.tl_app_find(cName, &path[0], C.int(len(path))) != 0
	return C.GoString(&path[0]), found
}

// OpenApp opens the app at a path, or brings it forward if it's running.
func OpenApp(path string) (App, error) {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	var raw C.tl_app
	var reason [errorMax]C.char
	if C.tl_app_launch(cPath, &raw, &reason[0], errorMax) == 0 {
		return App{}, errors.New(C.GoString(&reason[0]))
	}
	return appFrom(&raw), nil
}

// PIDs lists the running processes of apps matching any of the names.
func PIDs(names []string) []int {
	if len(names) == 0 {
		return nil
	}
	cNames := make([]*C.char, len(names))
	for index, name := range names {
		cNames[index] = C.CString(name)
		defer C.free(unsafe.Pointer(cNames[index]))
	}
	var found [1024]C.int
	count := min(int(C.tl_app_pids(&cNames[0], C.int(len(names)), &found[0], C.int(len(found)))), len(found))
	pids := make([]int, count)
	for index := range pids {
		pids[index] = int(found[index])
	}
	return pids
}
