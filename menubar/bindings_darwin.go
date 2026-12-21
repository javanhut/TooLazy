//go:build darwin

package main

import (
	"github.com/ebitengine/purego"
	"os"
	"path/filepath"
	"unsafe"
)

// These structs match the external UI host v1 ABI. The host copies all
// buffers before returning. Strings returned by it use the system allocator.
var (
	nativeAsk         func(*byte, *byte, *byte, *byte, *byte) *byte
	nativeAskSecret   func(*byte, *byte, *byte) *byte
	nativeConfirm     func(*byte, *byte, *byte) int32
	nativeTell        func(*byte, *byte)
	nativeRunningApps func() *byte
	nativeEditMenu    func()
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
	purego.RegisterLibFunc(&nativeAsk, h, "tl_ask")
	purego.RegisterLibFunc(&nativeAskSecret, h, "tl_ask_secret")
	purego.RegisterLibFunc(&nativeConfirm, h, "tl_confirm")
	purego.RegisterLibFunc(&nativeTell, h, "tl_tell")
	purego.RegisterLibFunc(&nativeRunningApps, h, "tl_running_apps")
	purego.RegisterLibFunc(&nativeEditMenu, h, "tl_edit_menu")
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
