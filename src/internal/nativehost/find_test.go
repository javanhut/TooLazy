package nativehost

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFind prefers what's beside the program, so an installed app uses its own parts.
func TestFind(t *testing.T) {
	const name = "toolazy-find-test"
	if got := Find(name); got != shared(name) {
		t.Errorf("without one beside it: %s", got)
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if program, err = filepath.EvalSymlinks(program); err != nil {
		t.Fatal(err)
	}
	beside := filepath.Join(filepath.Dir(program), name)
	if err := os.WriteFile(beside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(beside)
	if got := Find(name); got != beside {
		t.Errorf("found %s, not %s", got, beside)
	}
}
