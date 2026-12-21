package nativehost

import (
	"os"
	"path/filepath"

	"github.com/ebitengine/purego"
)

// Library is the file with everything TooLazy does through macOS, from host/ui.
const Library = "TooLazyUI.dylib"

func shared(name string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "TooLazy", "Host", name)
}

// Open loads the library. Nothing works without it, so it panics if it can't.
func Open() uintptr {
	library, err := purego.Dlopen(Find(Library), purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		panic("TooLazy's native library is missing. Build it with: sh scripts/build-overlay.sh\n" + err.Error())
	}
	return library
}
