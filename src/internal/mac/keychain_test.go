//go:build darwin

package mac

import (
	"os"
	"testing"
)

// TestSecret uses the real login keychain, under a name of its own, so it only runs
// when asked for.
func TestSecret(t *testing.T) {
	if os.Getenv("TOOLAZY_LIVE") == "" {
		t.Skip("set TOOLAZY_LIVE=1 to use the real keychain")
	}
	secret := Secret("temporary Keychain test " + t.TempDir())
	defer secret.Save("")
	for _, want := range []string{"", "first", "sécond", ""} {
		if err := secret.Save(want); err != nil {
			t.Fatal(err)
		}
		if got, err := secret.Read(); got != want || err != nil || secret.Exists() != (want != "") {
			t.Errorf("saved %q, got %q, %v, exists: %v", want, got, err, secret.Exists())
		}
	}
}
