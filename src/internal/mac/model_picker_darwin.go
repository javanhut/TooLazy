package mac

import (
	"strings"
	"unsafe"
)

// RememberModel has ChooseModel suggest a model the next time TooLazy starts.
func RememberModel(model string) {
	name := terminated(model)
	nativeRememberModel(name)
}

// ChooseModel returns the selected or manually entered ID, or "" on cancel.
// current is the model in use, or "" at the start.
func ChooseModel(host string, models []string, current string) string {
	name := terminated(host)
	list := terminated(strings.Join(models, "\n"))
	using := terminated(current)
	chosen := nativeChooseModel(name, list, using)
	if chosen == nil {
		return ""
	}
	defer freeHost(unsafe.Pointer(chosen))
	return fromHost(chosen)
}
