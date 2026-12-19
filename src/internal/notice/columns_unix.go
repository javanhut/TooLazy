//go:build unix

package notice

import (
	"syscall"
	"unsafe"
)

// columns is how wide the terminal behind a file descriptor is, or 0 if there's none.
func columns(descriptor uintptr) int {
	var size struct{ rows, columns, width, height uint16 }
	if _, _, problem := syscall.Syscall(syscall.SYS_IOCTL, descriptor, syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size))); problem != 0 {
		return 0
	}
	return int(size.columns)
}
