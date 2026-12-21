//go:build darwin

package fixture

import (
	"github.com/ebitengine/purego"
	"unsafe"

	"toolazy/src/internal/nativehost"
)

// These match the functions and structs in host/ui, so a change here has to be made
// there too. It copies all buffers before returning. The caller frees the strings it
// returns.
var (
	nativeFixtureRun   func(*byte, int32)
	nativeFixtureNudge func()
)
var freeHost func(unsafe.Pointer)

func init() {
	h := nativehost.Open()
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
