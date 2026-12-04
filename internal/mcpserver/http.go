package mcpserver

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"os"

	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
)

// The streamable-HTTP transport is for local clients only: a loopback address, a
// bearer token, no browsers.

// LoopbackAddr accepts only loopback listen addresses ("localhost" becomes
// 127.0.0.1); anything that would serve MCP on the network is refused.
func LoopbackAddr(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", errs.Usagef("--http must be host:port, e.g. 127.0.0.1:8765")
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", errs.Usagef("--http must be a loopback address (127.0.0.1 or ::1); icore does not serve MCP on the network")
	}
	return net.JoinHostPort(ip.String(), port), nil
}

// HTTPToken returns ICORE_MCP_TOKEN (fromEnv true), or a new random 256-bit token.
func HTTPToken() (token string, fromEnv bool, err error) {
	if t := os.Getenv("ICORE_MCP_TOKEN"); t != "" {
		if len(t) < 32 {
			return "", false, errs.Usagef("ICORE_MCP_TOKEN must be at least 32 characters")
		}
		return t, true, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(b), false, nil
}

// HTTPGuard serves only /mcp, refuses requests with an Origin header (browsers) and
// requires "Authorization: Bearer <token>", compared in constant time.
func HTTPGuard(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "browser requests are not allowed", http.StatusForbidden)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="icore-mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
