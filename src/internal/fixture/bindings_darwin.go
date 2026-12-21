//go:build darwin

package fixture

import (
	"github.com/ebitengine/purego"
	"os"
	"path/filepath"
	"unsafe"
)

// These structs match the external UI host v1 ABI. The host copies all
// buffers before returning. Strings returned by it use the system allocator.
var (
	nativeFixtureRun   func(*byte, int32)
	nativeFixtureNudge func()
)
var freeHost func(unsafe.Pointer)

func init() {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	path := filepath.Join(home, "Library", "Application Support", "TooLazy", "Host", "TooLazyUI-v1.dylib")
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		panic("Install the external TooLazy UI host v1: " + err.Error())
	}
	purego.RegisterLibFunc(&freeHost, purego.RTLD_DEFAULT, "free")
	purego.RegisterLibFunc(&nativeFixtureRun, h, "fixture_run")
	purego.RegisterLibFunc(&nativeFixtureNudge, h, "fixture_nudge")
}

func terminated(s string) *byte { return &append([]byte(s), 0)[0] }
func fromHost(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}
