package mac

// #include <stdlib.h>
// #include "mac.h"
import "C"

import (
	"errors"
	"unsafe"
)

// CanUseAccessibility and CanRecordScreen report the permissions macOS has given
// the app that started us.
func CanUseAccessibility() bool { return C.tl_trusted_ax() != 0 }
func CanRecordScreen() bool     { return C.tl_trusted_screen() != 0 }

// RequestPermissions has macOS ask the person for both.
func RequestPermissions() {
	C.tl_request_ax()
	C.tl_request_screen()
}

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
