//go:build darwin

package mac

import "testing"

func TestInsideApp(t *testing.T) {
	for path, want := range map[string]bool{
		"/Users/me/Applications/TooLazy.app/Contents/MacOS/toolazy": true,
		"/Users/me/go/bin/toolazy":                                  false,
		"/Users/me/TooLazy/toolazy":                                 false,
		"/Applications/Other.app/Contents/Resources/toolazy":        false,
	} {
		if got := insideApp(path); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
}
