package cli

import (
	"fmt"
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

func TestRenderTableAlignsAroundColour(t *testing.T) {
	var plain, colored strings.Builder
	rows := [][]string{{"r1", "succeeded", "x"}, {"run-two", "failed", "y"}}
	rows[1][2] = "failed" // a data column that happens to hold a status word
	renderTable(&plain, []string{"ID", "STATUS", "Z"}, rows, false)
	renderTable(&colored, []string{"ID", "STATUS", "Z"}, rows, true)
	if strings.Contains(colored.String(), ansiRed+"failed"+ansiReset+"\n") {
		t.Fatal("a non-status column was coloured")
	}
	if strings.Contains(plain.String(), "\033[") {
		t.Fatal("colour codes without colour")
	}
	strip := strings.NewReplacer(ansiRed, "", ansiGreen, "", ansiYellow, "", ansiDim, "", ansiBold, "", ansiReset, "")
	if strip.Replace(colored.String()) != plain.String() {
		t.Fatalf("colour changed the layout:\n%q\n%q", colored.String(), plain.String())
	}
	if !strings.Contains(colored.String(), ansiGreen+"succeeded") || !strings.Contains(colored.String(), ansiRed+"failed") {
		t.Fatal("status words not coloured")
	}
}

func TestNoColorWhenNotATerminalOrDisabled(t *testing.T) {
	a := &App{Stdout: &strings.Builder{}}
	if a.colorOn(a.Stdout) {
		t.Fatal("colour on a non-terminal writer")
	}
	t.Setenv("NO_COLOR", "1")
	if a.colorOn(os.Stdout) {
		t.Fatal("NO_COLOR ignored")
	}
}

func TestFollowRefusesSingleDocumentFormats(t *testing.T) {
	srv := fixtureServer(t)
	setupEnv(t, srv.URL)
	for _, f := range []string{"json", "yaml"} {
		code, _, errOut := runWith(t, "", "run", "logs", "6c1acd83-60ab-4bd9-93fd-67b3720994a9", "--follow", "-o", f)
		if code != ExitUsage || !strings.Contains(errOut, "jsonl") {
			t.Fatalf("--follow -o %s: exit %d %s", f, code, errOut)
		}
	}
}

func TestStreamStopsOnRepeatedPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Ignores the page number: always the same full page, no total.
		w.Header().Set("Content-Type", "application/json")
		var runs []string
		for i := 0; i < 100; i++ {
			runs = append(runs, fmt.Sprintf(`{"run_id":"r%d","status":"succeeded"}`, i))
		}
		io.WriteString(w, `{"runs":[`+strings.Join(runs, ",")+`],"total":0}`)
	}))
	t.Cleanup(srv.Close)
	setupEnv(t, srv.URL)
	code, out, errOut := runWith(t, "", "run", "list", "--all", "-o", "jsonl")
	if code == 0 || !strings.Contains(errOut, "same page twice") || strings.Count(out, "\n") != 100 {
		t.Fatalf("exit %d, %d lines, stderr %q", code, strings.Count(out, "\n"), errOut)
	}
}
