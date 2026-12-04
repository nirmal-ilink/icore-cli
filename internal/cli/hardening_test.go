package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckIDAndEscaping(t *testing.T) {
	for _, bad := range []string{"", " ", ".", "..", "a/b", "x\x1b[2J"} {
		if checkID("id", bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if checkID("id", "CRM-0061::CRM-0062") != nil {
		t.Error("pair id refused")
	}
	if got := escapePathSegments("/api/pipeline/a b?x"); got != "/api/pipeline/a%20b%3Fx" {
		t.Fatalf("escape: %q", got)
	}
	if got := oneLine("ok\x1b]0;evil\x07\nnext"); strings.ContainsAny(got, "\x1b\x07\n") {
		t.Fatalf("oneLine kept control characters: %q", got)
	}
}

func TestWriteFileAtomicRefusesOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.csv")
	if err := writeFileAtomic(p, []byte("1"), false); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p, []byte("2"), false); err == nil {
		t.Fatal("overwrote without --force")
	}
	if err := writeFileAtomic(p, []byte("3"), true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "3" {
		t.Fatalf("content %q", b)
	}
	n, err := csvRows([]byte("\xef\xbb\xbfh1,h2\n\"a\nb\",c\nd,e\n"))
	if err != nil || n != 2 {
		t.Fatalf("csvRows = %d, %v", n, err)
	}
}

func TestBulkAndResolveSafetyRules(t *testing.T) {
	srv, writes := fakeApp(t)
	setupEnv(t, srv.URL)
	if code, _, errOut := runWith(t, "", "review", "bulk", "--run", "r1", "--decision", "rejected"); code != ExitUsage || !strings.Contains(errOut, "--category") {
		t.Fatalf("bulk without category/status: exit %d %s", code, errOut)
	}
	if code, _, _ := runWith(t, "", "review", "bulk", "--run", "r1", "--category", "possible", "--decision", "rejected", "--domain", "a", "--domain", "b"); code != ExitUsage {
		t.Fatalf("bulk with two domains: exit %d", code)
	}
	for _, d := range []string{"rejected", "merged", "split"} {
		code, _, errOut := runWith(t, "", "pair", "resolve", "a::b", "--decision", d)
		if code != ExitUsage || !strings.Contains(errOut, "--yes") {
			t.Fatalf("resolve %s without --yes: exit %d %s", d, code, errOut)
		}
	}
	if writes.Load() != 0 {
		t.Fatalf("%d writes reached the server", writes.Load())
	}
	if code, _, _ := runWith(t, "", "run", "list", "--limit", "150", "--page", "2"); code != ExitUsage {
		t.Fatalf("--page with --limit above the maximum: exit %d", code)
	}
}

func TestRunWaitSurvivesTransientErrors(t *testing.T) {
	old := pollInterval
	pollInterval = 10 * time.Millisecond
	t.Cleanup(func() { pollInterval = old })
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case n <= 6: // two failed status checks (3 attempts each)
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"error":"warehouse starting"}`)
		case n == 7:
			io.WriteString(w, `{"run":{"run_id":"r1","status":"running","current_stage":"cleansing"},"stages":[]}`)
		default:
			io.WriteString(w, `{"run":{"run_id":"r1","status":"succeeded"},"stages":[]}`)
		}
	}))
	t.Cleanup(srv.Close)
	setupEnv(t, srv.URL)
	code, out, errOut := runWith(t, "", "run", "wait", "r1", "--json")
	if code != 0 || !strings.Contains(out, `"succeeded"`) {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}
