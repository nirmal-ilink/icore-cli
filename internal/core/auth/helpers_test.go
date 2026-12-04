package auth

import (
	"io"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func ioPipe() (*io.PipeReader, *io.PipeWriter) { return io.Pipe() }

// lineCapture records what Login prints so a test can read the authorize URL.
type lineCapture struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *lineCapture) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lineCapture) waitState(t *testing.T) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		s := l.buf.String()
		l.mu.Unlock()
		for _, f := range strings.Fields(s) {
			if strings.Contains(f, "/oidc/v1/authorize?") {
				u, err := url.Parse(f)
				if err == nil {
					q := u.Query()
					if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
						t.Fatalf("authorize URL lacks PKCE: %s", f)
					}
					return q.Get("state")
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no authorize URL printed")
	return ""
}
