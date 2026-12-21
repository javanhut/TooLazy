//go:build darwin

package keyboard

import (
	"os"
	"runtime"
	"testing"
)

// Reading the layout only works on the process's main thread.
func init() { runtime.LockOSThread() }

func TestMain(m *testing.M) {
	LoadLayout()
	os.Exit(m.Run())
}
