// Package nativehost finds the native parts of TooLazy, which are built from host/.
package nativehost

import (
	"os"
	"path/filepath"
)

// Find is where a native part is: beside this program, as in an installed app, or
// else where `imlazy host` puts it for plain builds and tests.
func Find(name string) string {
	if program, err := os.Executable(); err == nil {
		// The toolazy command is a link into the app.
		if real, err := filepath.EvalSymlinks(program); err == nil {
			program = real
		}
		if path := filepath.Join(filepath.Dir(program), name); exists(path) {
			return path
		}
	}
	return shared(name)
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
