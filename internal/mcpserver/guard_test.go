package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCleanResult(t *testing.T) {
	pat := "da" + "pi" + strings.Repeat("0a1b", 8)
	type rec struct {
		Name  string          `json:"name"`
		Extra json.RawMessage `json:"extra"`
	}
	in := rec{Name: "Saint" + string(rune(0x202e)) + "Luke" + string(rune(0xE0041)) + "s" + string(rune(0x200b)) + " token " + pat, Extra: json.RawMessage(`{"note":"ok` + string(rune(0x2028)) + `bye"}`)}
	out, err := cleanResult(in)
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "SaintLukes token [REDACTED]" || string(out.Extra) != `{"note":"okbye"}` {
		t.Errorf("cleaned: %q %s", out.Name, out.Extra)
	}
	big := rec{Name: strings.Repeat("x", maxToolResult)}
	if _, err := cleanResult(big); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Errorf("oversized result: %v", err)
	}
}

func TestHTTPGuard(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	h := HTTPGuard("s3cret-token-0123456789abcdef0123", next)
	for _, c := range []struct {
		path, auth, origin string
		want               int
	}{
		{"/mcp", "Bearer s3cret-token-0123456789abcdef0123", "", 299},
		{"/mcp", "", "", 401},
		{"/mcp", "Bearer wrong", "", 401},
		{"/mcp", "bearer s3cret-token-0123456789abcdef0123", "", 401},
		{"/mcp", "Bearer s3cret-token-0123456789abcdef0123", "https://evil.example", 403},
		{"/mcp", "Bearer s3cret-token-0123456789abcdef0123", "null", 403},
		{"/other", "Bearer s3cret-token-0123456789abcdef0123", "", 404},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8765"+c.path, nil)
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%+v: got %d", c, w.Code)
		}
	}
	for addr, ok := range map[string]bool{"127.0.0.1:8765": true, "localhost:0": true, "[::1]:9": true,
		"0.0.0.0:8765": false, ":8765": false, "10.0.0.5:80": false, "example.com:80": false, "8765": false} {
		if _, err := LoopbackAddr(addr); (err == nil) != ok {
			t.Errorf("LoopbackAddr(%q) err=%v", addr, err)
		}
	}
	t.Setenv("ICORE_MCP_TOKEN", "short")
	if _, _, err := HTTPToken(); err == nil {
		t.Error("short ICORE_MCP_TOKEN accepted")
	}
	t.Setenv("ICORE_MCP_TOKEN", "")
	a, _, _ := HTTPToken()
	b, _, _ := HTTPToken()
	if len(a) != 64 || a == b {
		t.Errorf("random tokens: %q %q", a, b)
	}
}

// TestMCPConfirmationIsBoundToTheCall: an answer counts once, for the exact call it
// was asked about, and only for a few minutes.
func TestConfirmationIsBoundToTheCall(t *testing.T) {
	mk := func(args string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "icore_cancel_run", Arguments: json.RawMessage(args)}}
	}
	now := time.Now()
	st := newCallState(mk(`{"run_id":"r1","confirm":true}`), now)
	if err := spendCallState(mk(`{"run_id":"r2","confirm":true}`), st, now); err == nil {
		t.Error("an answer for r1 approved r2")
	}
	if err := spendCallState(mk(`{"confirm":true, "run_id":"r1"}`), st, now.Add(confirmTTL+time.Second)); err == nil {
		t.Error("an expired answer was accepted")
	}
	if err := spendCallState(mk(`{"confirm":true, "run_id":"r1"}`), st, now); err != nil {
		t.Errorf("the answer for this call (reformatted arguments): %v", err)
	}
	if err := spendCallState(mk(`{"run_id":"r1","confirm":true}`), st, now); err == nil {
		t.Error("an answer was used twice")
	}
	if err := spendCallState(mk(`{"run_id":"r1","confirm":true}`), "garbage", now); err == nil {
		t.Error("a forged state was accepted")
	}
}

func TestWriteBudgetWindow(t *testing.T) {
	var b writeBudget
	b.limit = 1
	now := time.Now()
	if b.take(now) != nil || b.take(now.Add(time.Minute)) == nil || b.take(now.Add(writeWindow+time.Second)) != nil {
		t.Error("budget window")
	}
}
