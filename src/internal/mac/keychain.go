package mac

// #cgo LDFLAGS: -framework Security
// #include <stdlib.h>
// #include "mac.h"
import "C"

import (
	"errors"
	"unsafe"
)

// Secret is the name of something kept in the person's login keychain.
type Secret string

// Exists is whether it was saved. macOS never asks the person about this.
func (s Secret) Exists() bool {
	name := C.CString(string(s))
	defer C.free(unsafe.Pointer(name))
	return C.tl_secret_exists(name) != 0
}

// Read returns the secret, or "" if there's none. If another build of TooLazy saved
// it, macOS first asks the person, and this waits for the answer.
func (s Secret) Read() (string, error) {
	name := C.CString(string(s))
	defer C.free(unsafe.Pointer(name))
	var value *C.char
	if err := secretProblem(C.tl_secret_read(name, &value)); err != nil || value == nil {
		return "", err
	}
	defer C.free(unsafe.Pointer(value))
	return C.GoString(value), nil
}

// Save replaces the secret. "" removes it.
func (s Secret) Save(value string) error {
	name, text := C.CString(string(s)), C.CString(value)
	defer C.free(unsafe.Pointer(name))
	defer C.free(unsafe.Pointer(text))
	return secretProblem(C.tl_secret_save(name, text))
}

func secretProblem(status C.int) error {
	if status == 0 {
		return nil
	}
	text := C.tl_secret_problem(status)
	defer C.free(unsafe.Pointer(text))
	return errors.New(C.GoString(text))
}
