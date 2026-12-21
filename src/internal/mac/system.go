//go:build darwin

package mac

import (
	"errors"
	"strconv"
	"strings"
)

// CanUseAccessibility and CanRecordScreen report the permissions macOS has given
// us, or the app that started us (see Itself).
func CanUseAccessibility() bool { return nativeTrustedAx() != 0 }
func CanRecordScreen() bool     { return nativeTrustedScreen() != 0 }

// RequestAccessibility, RequestScreenRecording and RequestMicrophone
// have macOS ask the person, and return at once. Only they can answer. macOS asks
// about some of these once, and after that only System Settings can change them.
func RequestAccessibility()   { nativeRequestAx() }
func RequestScreenRecording() { nativeRequestScreen() }
func RequestMicrophone()      { nativeRequestMicrophone() }

// Launcher is the app that started us, going by our parent processes. macOS
// attributes our permissions to it, unless Itself. "" if there's none, as over SSH.
func Launcher() string {
	var name [TL_VALUE_MAX]byte
	if nativeLauncher(&name[0], int32(len(name))) == 0 {
		return ""
	}
	return fromHost(&name[0])
}

// Alert shows a message, and waits until the person has read it.
func Alert(text string) {
	cText := terminated(text)
	nativeAlert(cText)
}

// OpenPrivacySettings shows a page of Privacy & Security in System Settings.
func OpenPrivacySettings(page string) {
	cPage := terminated(page)
	nativeOpenPrivacy(cPage)
}

// OpenVoiceControlSettings shows Voice Control in System Settings. Only the person
// turns it on.
func OpenVoiceControlSettings() { nativeOpenVoiceControl() }

// ShowDragHelper puts TooLazy's icon beside System Settings, for the person to drag
// into the list there. It takes the installed app, and Run.
func ShowDragHelper(text string) {
	cText := terminated(text)
	nativeGuideShow(cText)
}

// HideDragHelper puts the icon away again.
func HideDragHelper() { nativeGuideHide() }

// App is a running app.
type App struct {
	PID    int
	Name   string
	Bundle string // identity, such as com.apple.TextEdit
	Path   string
}

func appFrom(raw *nativeApp) App {
	return App{int(raw.pid), fromHost(&raw.name[0]), fromHost(&raw.bundle[0]), fromHost(&raw.path[0])}
}

// FrontApp is the app in front, if any.
func FrontApp() (App, bool) {
	var raw nativeApp
	found := nativeAppFront(&raw) != 0
	return appFrom(&raw), found
}

// AppByPID is the app a process belongs to.
func AppByPID(pid int) (App, bool) {
	var raw nativeApp
	found := nativeAppPid(int32(pid), &raw) != 0
	return appFrom(&raw), found
}

// RunningApp finds a running app by name, bundle identity or file name.
func RunningApp(name string) (App, bool) {
	cName := terminated(name)
	var raw nativeApp
	found := nativeAppNamed(cName, &raw) != 0
	return appFrom(&raw), found
}

// FindApp finds an installed app's path by name or bundle identity.
func FindApp(name string) (string, bool) {
	cName := terminated(name)
	var path [TL_PATH_MAX]byte
	found := nativeAppFind(cName, &path[0], int32(len(path))) != 0
	return fromHost(&path[0]), found
}

// OpenApp opens the app at a path, or brings it forward if it's running.
func OpenApp(path string) (App, error) {
	cPath := terminated(path)
	var raw nativeApp
	var reason [errorMax]byte
	if nativeAppLaunch(cPath, &raw, &reason[0], errorMax) == 0 {
		return App{}, errors.New(fromHost(&reason[0]))
	}
	return appFrom(&raw), nil
}

// PIDs lists the running processes of apps matching any of the names.
func PIDs(names []string) []int {
	if len(names) == 0 {
		return nil
	}
	cNames := make([]*byte, len(names))
	for index, name := range names {
		cNames[index] = terminated(name)
	}
	var found [1024]int32
	count := min(int(nativeAppPids(&cNames[0], int32(len(names)), &found[0], int32(len(found)))), len(found))
	pids := make([]int, count)
	for index := range pids {
		pids[index] = int(found[index])
	}
	return pids
}

// OpenApps are the apps the person has open: the ones in the Dock, apart from this
// one. Only their PID and Name are filled in.
func OpenApps() (apps []App) {
	var list [16384]byte
	nativeAppsOpen(&list[0], int32(len(list)))
	for _, line := range strings.Split(fromHost(&list[0]), "\n") {
		pid, name, ok := strings.Cut(line, "\t")
		if number, err := strconv.Atoi(pid); ok && err == nil && name != "" {
			apps = append(apps, App{PID: number, Name: name})
		}
	}
	return apps
}
