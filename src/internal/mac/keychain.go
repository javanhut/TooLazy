//go:build darwin

package mac

import (
	"errors"
	"unsafe"
)

// Secret is the name of something kept in the person's login keychain.
type Secret string

// Exists is whether it was saved. macOS never asks the person about this.
func (s Secret) Exists() bool {
	name := terminated(string(s))
	return nativeSecretExists(name) != 0
}

// Read returns the secret, or "" if there's none. If another build of TooLazy saved
// it, macOS first asks the person, and this waits for the answer.
func (s Secret) Read() (string, error) {
	name := terminated(string(s))
	var value *byte
	if err := secretProblem(nativeSecretRead(name, &value)); err != nil || value == nil {
		return "", err
	}
	defer freeHost(unsafe.Pointer(value))
	return fromHost(value), nil
}

// Save replaces the secret. "" removes it.
func (s Secret) Save(value string) error {
	name, text := terminated(string(s)), terminated(value)
	return secretProblem(nativeSecretSave(name, text))
}

func secretProblem(status int32) error {
	if status == 0 {
		return nil
	}
	text := nativeSecretProblem(status)
	defer freeHost(unsafe.Pointer(text))
	return errors.New(fromHost(text))
}
