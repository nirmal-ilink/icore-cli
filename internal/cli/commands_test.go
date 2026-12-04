package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spf13/cobra"
)

var update = flag.Bool("update", false, "rewrite golden files")

// fakeApp serves a tiny iCORE and counts write requests.
func fakeApp(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			io.WriteString(w, `{}`)
			return
		}
		if r.Method != http.MethodGet {
			writes.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/connectors" && r.Method == http.MethodGet:
			io.WriteString(w, `{"connectors":[{"connectionId":"c1","connectionName":"CRM","sourceType":"sqlserver","domain":"healthcare","status":"active","dataOrigin":"eval","sourceConfiguration":{"server":"s","password":"••••••"},"tblConfiguration":{"dbo":[{"table_name":"t","load_type":"full"}]}}]}`)
		case r.URL.Path == "/api/connectors" && r.Method == http.MethodPost:
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			form := body["formValues"].(map[string]any)
			if form["password"] != "from-env" {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"wrong secret"}`)
				return
			}
			io.WriteString(w, `{"connectionId":"new-1"}`)
		case r.URL.Path == "/api/pipeline" && r.Method == http.MethodGet:
			io.WriteString(w, `{"runs":[{"run_id":"r1","status":"succeeded"},{"run_id":"r2","status":"failed"}],"total":2}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"Not found"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &writes
}

func runWith(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Execute(context.Background(), args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func setupEnv(t *testing.T, appURL string) {
	t.Setenv("ICORE_CONFIG_DIR", t.TempDir())
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	t.Setenv("ICORE_TOKEN", "tok")
	t.Setenv("ICORE_APP_URL", appURL)
	t.Setenv("ICORE_NO_UPDATE_NOTIFIER", "1")
}

func TestDryRunsSendNothing(t *testing.T) {
	srv, writes := fakeApp(t)
	setupEnv(t, srv.URL)
	spec := filepath.Join(t.TempDir(), "s.yaml")
	os.WriteFile(spec, []byte("type: sqlserver\nname: x\ndomain: healthcare\nsettings: {server: s, database: d, user: u}\ntables: [{schema: dbo, table: t}]\n"), 0o600)
	for _, args := range [][]string{
		{"connector", "create", "-f", spec, "--dry-run", "--json"},
		{"connector", "delete", "c1", "--dry-run", "--json"},
		{"run", "start", "--connector", "c1", "--dry-run", "--json"},
		{"run", "cancel", "r1", "--dry-run", "--json"},
		{"pair", "resolve", "a::b", "--decision", "rejected", "--dry-run", "--json"},
		{"pair", "undo", "a::b", "--decision-id", "d1", "--dry-run", "--json"},
		{"review", "bulk-undo", "11111111-1111-1111-1111-111111111111", "--run", "r1", "--dry-run", "--json"},
	} {
		code, out, errOut := runWith(t, "", args...)
		if code != 0 {
			t.Fatalf("%v: exit %d %s", args, code, errOut)
		}
		var d map[string]any
		if err := json.Unmarshal([]byte(out), &d); err != nil || d["dry_run"] != true {
			t.Fatalf("%v: %s", args, out)
		}
	}
	if writes.Load() != 0 {
		t.Fatalf("dry runs sent %d write request(s)", writes.Load())
	}
}

func TestConnectorCreateSecretOnlyFromEnvOrStdin(t *testing.T) {
	srv, writes := fakeApp(t)
	setupEnv(t, srv.URL)
	spec := filepath.Join(t.TempDir(), "s.json")
	os.WriteFile(spec, []byte(`{"type":"sqlserver","name":"x","domain":"healthcare","settings":{"server":"s","database":"d","user":"u"},"tables":[{"schema":"dbo","table":"t"}]}`), 0o600)
	if code, _, errOut := runWith(t, "", "connector", "create", "-f", spec); code != ExitUsage || !strings.Contains(errOut, "--secret-env") {
		t.Fatalf("no secret source: exit %d %s", code, errOut)
	}
	t.Setenv("CRM_PW", "from-env")
	code, out, errOut := runWith(t, "", "connector", "create", "-f", spec, "--secret-env", "CRM_PW", "--json")
	if code != 0 || !strings.Contains(out, "new-1") {
		t.Fatalf("create: exit %d %s %s", code, out, errOut)
	}
	if strings.Contains(out+errOut, "from-env") {
		t.Fatal("secret echoed")
	}
	code, _, _ = runWith(t, "from-env\n", "connector", "create", "-f", spec, "--secret-stdin", "--json")
	if code != 0 || writes.Load() != 2 {
		t.Fatalf("stdin secret: exit %d writes %d", code, writes.Load())
	}
}

func TestQuietAndPipedTableOutput(t *testing.T) {
	srv, _ := fakeApp(t)
	setupEnv(t, srv.URL)
	_, out, _ := runWith(t, "", "run", "list", "-q")
	if out != "r1\nr2\n" {
		t.Fatalf("-q output %q", out)
	}
	_, out, _ = runWith(t, "", "run", "list")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "ID\tSTATUS") {
		t.Fatalf("piped table must be tab-separated with a header:\n%s", out)
	}
	_, out, _ = runWith(t, "", "connector", "list", "-o", "jsonl")
	if n := strings.Count(out, "\n"); n != 1 || strings.Contains(out, "••") {
		t.Fatalf("jsonl: %q", out)
	}
	code, out, errOut := runWith(t, "", "connector", "get", "missing", "--json")
	if code != ExitNotFound || out != "" || !strings.Contains(errOut, `"not_found"`) {
		t.Fatalf("not found: exit %d stdout %q stderr %q", code, out, errOut)
	}
}

func TestListFlagValidation(t *testing.T) {
	srv, _ := fakeApp(t)
	setupEnv(t, srv.URL)
	for _, args := range [][]string{
		{"run", "list", "--limit", "0"},
		{"run", "list", "--page", "0"},
		{"run", "list", "--all", "--page", "2"},
		{"run", "list", "--status", "exploded"},
		{"pair", "list", "--min-confidence", "2"},
		{"pair", "list", "--category", "maybe"},
		{"audit", "list", "--since", "yesterday"},
		{"run", "logs", "r1", "--limit", "9999"},
	} {
		if code, _, _ := runWith(t, "", args...); code != ExitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, ExitUsage)
		}
	}
}

// walk visits every command in the tree.
func walk(c *cobra.Command, f func(*cobra.Command)) {
	f(c)
	for _, s := range c.Commands() {
		if !s.Hidden {
			walk(s, f)
		}
	}
}

func TestEveryCommandHasHelpAndExamples(t *testing.T) {
	root := NewRootCmd(&App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard})
	walk(root, func(c *cobra.Command) {
		if c.Name() == "help" || strings.HasPrefix(c.CommandPath(), "icore completion") {
			return
		}
		if c.Short == "" {
			t.Errorf("%s: no one-line summary", c.CommandPath())
		}
		if c.Runnable() && strings.Count(strings.TrimSpace(c.Example), "\n")+1 < 2 && true {
			t.Errorf("%s: fewer than 2 examples", c.CommandPath())
		}
	})
}

// TestHelpGolden pins every command's --help. Run `go test ./internal/cli -run Golden -update`
// after an intended change and review the diff.
func TestHelpGolden(t *testing.T) {
	t.Setenv("ICORE_NO_UPDATE_NOTIFIER", "1")
	root := NewRootCmd(&App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard})
	var paths []string
	walk(root, func(c *cobra.Command) {
		if c.Name() != "help" && !strings.HasPrefix(c.CommandPath(), "icore completion ") {
			paths = append(paths, c.CommandPath())
		}
	})
	sort.Strings(paths)
	dir := filepath.Join("testdata", "help")
	for _, p := range paths {
		args := append(strings.Fields(p)[1:], "--help")
		var out bytes.Buffer
		code := Execute(context.Background(), args, strings.NewReader(""), &out, io.Discard)
		if code != 0 {
			t.Fatalf("%s --help: exit %d", p, code)
		}
		file := filepath.Join(dir, strings.ReplaceAll(p, " ", "_")+".txt")
		if *update {
			os.MkdirAll(dir, 0o755)
			if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: missing golden file (run with -update): %v", p, err)
		}
		if string(want) != out.String() {
			t.Errorf("%s --help changed; review and run with -update.\n--- want\n%s\n--- got\n%s", p, want, out.String())
		}
	}
}
