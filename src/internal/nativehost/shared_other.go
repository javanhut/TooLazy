//go:build !darwin

package nativehost

// shared leaves finding it to the PATH.
func shared(name string) string { return name }
