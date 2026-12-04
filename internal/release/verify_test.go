package release

import (
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestSigstoreVerifierAgainstPublishedRelease checks the real verifier against the
// published v0.0.2 release (network). Set ICORE_OFFLINE=1 to skip.
func TestSigstoreVerifierAgainstPublishedRelease(t *testing.T) {
	if os.Getenv("ICORE_OFFLINE") == "1" {
		t.Skip("offline")
	}
	hc := &http.Client{Timeout: 60 * time.Second}
	get := func(u string) []byte {
		res, err := hc.Get(u)
		if err != nil {
			t.Skipf("network unavailable: %v", err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("GET %s: %s", u, res.Status)
		}
		return b
	}
	base := DefaultBase + "/download/v0.0.2/"
	sums := get(base + "checksums.txt")
	bundle := get(base + "checksums.txt.sigstore.json")
	v := SigstoreVerifier(t.TempDir(), nil)
	if err := v(sums, bundle); err != nil {
		t.Fatalf("published release did not verify: %v", err)
	}
	tampered := append([]byte{}, sums...)
	tampered[0] ^= 1
	if err := v(tampered, bundle); err == nil {
		t.Fatal("tampered checksums.txt verified")
	}
}
