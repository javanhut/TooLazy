package mac

// #include <stdlib.h>
// char *tl_choose_model(const char *host, const char *models, const char *current);
import "C"

import (
	"strings"
	"unsafe"
)

// ChooseModel returns the selected or manually entered ID, or "" on cancel.
// current is the model in use, or "" at the start.
func ChooseModel(host string, models []string, current string) string {
	name := C.CString(host)
	defer C.free(unsafe.Pointer(name))
	list := C.CString(strings.Join(models, "\n"))
	defer C.free(unsafe.Pointer(list))
	using := C.CString(current)
	defer C.free(unsafe.Pointer(using))
	chosen := C.tl_choose_model(name, list, using)
	if chosen == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(chosen))
	return C.GoString(chosen)
}
