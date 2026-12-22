package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// TestVectors has fixed inputs and results, which the Android app's WireTest has too. If
// one side changes, both have to, and phones have to be paired again.
func TestVectors(t *testing.T) {
	mac, phone := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	sum := sha256.Sum256(approval(mac, phone, "00112233445566778899aabbccddeeff", "Allow the AI to click “Send”?", "In Mail.\nZoë 🦥"))
	if got := hex.EncodeToString(sum[:]); got != "a74b38355f8340bae0cbe41e615a5ce649e62bd7544a37da9be4f25d7bebf5d5" {
		t.Errorf("approval: %s", got)
	}
	if got := matching(mac, phone, []byte{1, 2, 3}, strings.Repeat("ef", 32)); got != "404 844" {
		t.Errorf("matching: %s", got)
	}
}
