//go:build darwin

package main

import (
	"github.com/ebitengine/purego"
	"os"
	"path/filepath"
	"unsafe"
)

// These match the functions and structs in host/ui, so a change here has to be made
// there too. It copies all buffers before returning. The caller frees the strings it
// returns.
var (
	nativeAsk         func(*byte, *byte, *byte, *byte, *byte) *byte
	nativeAskSecret   func(*byte, *byte, *byte) *byte
	nativeConfirm     func(*byte, *byte, *byte) int32
	nativeTell        func(*byte, *byte)
	nativeRunningApps func() *byte
	nativeEditMenu    func()
	nativeCodeShow    func(*byte, *byte, *byte, int32)
	nativeCodeOpen    func() int32
	nativeCodeClose   func()
)
var freeHost func(unsafe.Pointer)

func init() {
	program, err := os.Executable()
	if err != nil {
		panic(err)
	}
	home, _ := os.UserHomeDir()
	// In its own app, or else where `imlazy host` puts it. See src/internal/nativehost.
	path := filepath.Join(filepath.Dir(program), "TooLazyUI.dylib")
	if _, err := os.Stat(path); err != nil {
		path = filepath.Join(home, "Library", "Application Support", "TooLazy", "Host", "TooLazyUI.dylib")
	}
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		panic("TooLazy's native library is missing. Build it with: sh scripts/build-overlay.sh\n" + err.Error())
	}
	purego.RegisterLibFunc(&freeHost, purego.RTLD_DEFAULT, "free")
	purego.RegisterLibFunc(&nativeAsk, h, "tl_ask")
	purego.RegisterLibFunc(&nativeAskSecret, h, "tl_ask_secret")
	purego.RegisterLibFunc(&nativeConfirm, h, "tl_confirm")
	purego.RegisterLibFunc(&nativeTell, h, "tl_tell")
	purego.RegisterLibFunc(&nativeRunningApps, h, "tl_running_apps")
	purego.RegisterLibFunc(&nativeEditMenu, h, "tl_edit_menu")
	purego.RegisterLibFunc(&nativeCodeShow, h, "tl_code_show")
	purego.RegisterLibFunc(&nativeCodeOpen, h, "tl_code_open")
	purego.RegisterLibFunc(&nativeCodeClose, h, "tl_code_close")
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
