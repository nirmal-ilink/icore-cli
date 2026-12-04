package client

import (
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCorporateNetwork runs in a child process: net/http reads HTTPS_PROXY once per
// process, so the proxy settings must be in place before the first request.
func TestCorporateNetwork(t *testing.T) {
	if os.Getenv("ICORE_PROXY_CHILD") == "1" {
		corporateNetwork(t)
		return
	}
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":true}`)
	}))
	defer api.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: api.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	tunnels := make(chan string, 10)
	// A CONNECT proxy. httptest certificates name example.com, so the client asks for
	// example.com:<port> and the proxy connects it to the test server.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		tunnels <- r.Host
		_, port, _ := net.SplitHostPort(r.Host)
		dst, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		// Take the connection first, then answer the CONNECT on it: a 200 written
		// through the ResponseWriter before Hijack can be lost.
		src, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			dst.Close()
			return
		}
		if _, err := io.WriteString(src, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			src.Close()
			dst.Close()
			return
		}
		go func() { _, _ = io.Copy(dst, src); dst.Close() }()
		go func() { _, _ = io.Copy(src, dst); src.Close() }()
	}))
	defer proxy.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(api.URL, "https://"))

	cmd := exec.Command(os.Args[0], "-test.run=^TestCorporateNetwork$", "-test.v")
	cmd.Env = append(os.Environ(), "ICORE_PROXY_CHILD=1", "HTTPS_PROXY="+proxy.URL, "NO_PROXY=nothing.invalid",
		"ICORE_TEST_TARGET=https://example.com:"+port, "ICORE_TEST_CA="+ca)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	close(tunnels)
	n := 0
	for h := range tunnels {
		if h != "example.com:"+port {
			t.Errorf("tunnel to %s", h)
		}
		n++
	}
	if n < 2 {
		t.Errorf("HTTPS_PROXY was used %d times, want 2 (refused and accepted)", n)
	}
}

func corporateNetwork(t *testing.T) {
	target, ca := os.Getenv("ICORE_TEST_TARGET"), os.Getenv("ICORE_TEST_CA")
	// Without the extra CA the private certificate is refused: verification is on.
	hc, err := NewHTTP("", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hc.Get(target); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("untrusted certificate accepted: %v", err)
	}
	// With --ca-cert it is trusted, and system roots are still in the pool.
	hc, err = NewHTTP(ca, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tr := hc.Transport.(*http.Transport)
	if tr.TLSClientConfig.InsecureSkipVerify || tr.TLSClientConfig.MinVersion < 0x0303 {
		t.Fatal("TLS settings weakened")
	}
	res, err := hc.Get(target)
	if err != nil {
		t.Fatalf("with --ca-cert through the proxy: %v", err)
	}
	res.Body.Close()
	// NO_PROXY is honoured.
	req, _ := http.NewRequest(http.MethodGet, "https://nothing.invalid/", nil)
	if u, _ := tr.Proxy(req); u != nil {
		t.Errorf("NO_PROXY ignored: %v", u)
	}
	if _, err := NewHTTP(filepath.Join(t.TempDir(), "missing.pem"), time.Second); err == nil {
		t.Error("a missing CA file was accepted")
	}
}
