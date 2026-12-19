package mac

// #include <stdlib.h>
// char *tl_choose_model(const char *host, const char *models);
import "C"

import (
	"strings"
	"unsafe"
)

// ChooseModel returns the selected or manually entered ID, or "" on cancel.
func ChooseModel(host string, models []string) string {
	name := C.CString(host)
	defer C.free(unsafe.Pointer(name))
	list := C.CString(strings.Join(models, "\n"))
	defer C.free(unsafe.Pointer(list))
	chosen := C.tl_choose_model(name, list)
	if chosen == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(chosen))
	return C.GoString(chosen)
}
