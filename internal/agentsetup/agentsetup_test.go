package agentsetup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
)

func TestInstallJSONMerge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude_desktop_config.json")
	os.WriteFile(path, []byte(`{"globalShortcut":"Ctrl+Space","mcpServers":{"other":{"command":"x","args":["y"]}}}`), 0o600)
	l := Launch{Name: "icore", Command: "/usr/local/bin/icore", Args: []string{"mcp", "serve"}}

	var res InstallResult
	if err := InstallJSON(path, l, true, false, &res); err != nil || !res.Changed {
		t.Fatalf("dry run: %v %+v", err, res)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "icore") {
		t.Fatal("dry run wrote the file")
	}
	res = InstallResult{}
	if err := InstallJSON(path, l, false, false, &res); err != nil || !res.Changed || res.Backup == "" {
		t.Fatalf("install: %v %+v", err, res)
	}
	var doc map[string]any
	b, _ := os.ReadFile(path)
	json.Unmarshal(b, &doc)
	servers := doc["mcpServers"].(map[string]any)
	if doc["globalShortcut"] != "Ctrl+Space" || servers["other"] == nil || servers["icore"] == nil {
		t.Errorf("merge lost data: %s", b)
	}
	if old, _ := os.ReadFile(res.Backup); !strings.Contains(string(old), "other") || strings.Contains(string(old), "icore") {
		t.Errorf("backup: %s", old)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode changed to %v", fi.Mode().Perm())
		}
	}
	res = InstallResult{}
	if err := InstallJSON(path, l, false, false, &res); err != nil || res.Changed {
		t.Errorf("second install should be a no-op: %v %+v", err, res)
	}
	l2 := l
	l2.Args = []string{"mcp", "serve", "--allow-write"}
	if err := InstallJSON(path, l2, false, false, &InstallResult{}); errs.From(err).Code != errs.Conflict {
		t.Errorf("different entry without --force: %v", err)
	}
	if err := InstallJSON(path, l2, false, true, &InstallResult{}); err != nil {
		t.Errorf("--force: %v", err)
	}

	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{"mcpServers": {`), 0o600)
	if err := InstallJSON(bad, l, false, false, &InstallResult{}); err == nil {
		t.Error("invalid JSON was overwritten")
	}
	fresh := filepath.Join(dir, "new", "c.json")
	if err := InstallJSON(fresh, l, false, false, &InstallResult{}); err != nil {
		t.Errorf("new file: %v", err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link.json")
		os.Symlink(path, link)
		if err := InstallJSON(link, l, false, true, &InstallResult{}); err == nil {
			t.Error("wrote through a symlink")
		}
	}
}

func TestInstallCodexAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	orig := "# my settings\nmodel = \"o4\"\n\n[mcp_servers.other]\ncommand = \"x\"\n"
	os.WriteFile(path, []byte(orig), 0o600)
	l := Launch{Name: "icore", Command: `C:\Program Files\icore\icore.exe`, Args: []string{"mcp", "serve"}}
	res := InstallResult{}
	if err := InstallCodex(path, l, false, false, &res); err != nil || !res.Changed {
		t.Fatalf("%v %+v", err, res)
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), orig) || !strings.Contains(string(b), "[mcp_servers.icore]\ncommand = \"C:\\\\Program Files\\\\icore\\\\icore.exe\"\nargs = [\"mcp\", \"serve\"]\n") {
		t.Errorf("file:\n%s", b)
	}
	if err := InstallCodex(path, l, false, false, &InstallResult{}); err != nil {
		t.Errorf("same entry again: %v", err)
	}
	l.Args = append(l.Args, "--allow-write")
	if err := InstallCodex(path, l, false, true, &InstallResult{}); errs.From(err).Code != errs.Conflict {
		t.Errorf("existing table must not be rewritten: %v", err)
	}
}

func TestClientSnippets(t *testing.T) {
	l := Launch{Name: "icore", Command: "/opt/homebrew/bin/icore", Args: []string{"mcp", "serve", "--profile", "it's"}}
	for _, c := range Clients {
		cfg, err := ConfigFor(c.Name, l)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(cfg.Snippet, "/opt/homebrew/bin/icore") || cfg.Docs == "" {
			t.Errorf("%s: %+v", c.Name, cfg)
		}
		if strings.HasPrefix(cfg.Snippet, "{") {
			normJSON(t, cfg.Snippet)
		}
	}
	words := []string{"claude", "mcp", "add", "--", "/opt/homebrew/bin/icore", "--profile", "it's"}
	if got := ShellJoin(words, false); got != `claude mcp add -- /opt/homebrew/bin/icore --profile 'it'\''s'` {
		t.Errorf("posix: %s", got)
	}
	if got := ShellJoin(words, true); got != `claude mcp add -- /opt/homebrew/bin/icore --profile 'it''s'` {
		t.Errorf("powershell: %s", got)
	}
	if got := ShellJoin([]string{`C:\Program Files\icore.exe`, "mcp"}, true); got != `& 'C:\Program Files\icore.exe' mcp` {
		t.Errorf("powershell quoted command: %s", got)
	}
	if _, err := ConfigFor("notepad", l); err == nil {
		t.Error("unknown client accepted")
	}
	for _, n := range []string{"icore", "icore-prod", "a_b", "9x"} {
		if CheckServerName(n) != nil {
			t.Errorf("%q rejected", n)
		}
	}
	for _, n := range []string{"", "a b", "x;rm", "../x", "-h", "_x", strings.Repeat("a", 65)} {
		if CheckServerName(n) == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

func TestInstallJSONKeepsOrderAndValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	orig := `{"zeta":1,"big":12345678901234567890,"html":"<a&b>","mcpServers":{"other":{"command":"x"}},"alpha":true}`
	os.WriteFile(path, []byte(orig), 0o600)
	l := Launch{Name: "icore", Command: "icore", Args: []string{"mcp", "serve"}}
	if err := InstallJSON(path, l, false, false, &InstallResult{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	got := string(b)
	for _, want := range []string{"12345678901234567890", `"<a&b>"`} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %s:\n%s", want, got)
		}
	}
	order := []string{`"zeta"`, `"big"`, `"html"`, `"mcpServers"`, `"other"`, `"icore"`, `"alpha"`}
	last := -1
	for _, k := range order {
		i := strings.Index(got, k)
		if i < last {
			t.Errorf("key order changed at %s:\n%s", k, got)
		}
		last = i
	}
	nullFile := filepath.Join(t.TempDir(), "n.json")
	os.WriteFile(nullFile, []byte("null\n"), 0o600)
	if err := InstallJSON(nullFile, l, false, false, &InstallResult{}); err != nil {
		t.Errorf("null document: %v", err)
	}
	for _, bad := range []string{`[1]`, `{"a":1} {"b":2}`, `{"mcpServers":[]}`} {
		f := filepath.Join(t.TempDir(), "b.json")
		os.WriteFile(f, []byte(bad), 0o600)
		if err := InstallJSON(f, l, false, false, &InstallResult{}); err == nil {
			t.Errorf("%s was edited", bad)
		}
	}
}

func TestInstallCodexFindsAnyForm(t *testing.T) {
	l := Launch{Name: "icore", Command: "icore", Args: []string{"mcp", "serve"}}
	for _, existing := range []string{
		"[mcp_servers.icore] # mine\ncommand = \"other\"\n",
		"[ mcp_servers.icore ]\ncommand = \"other\"\n",
		"[mcp_servers]\nicore = { command = \"other\" }\n",
		"mcp_servers.icore.command = \"other\"\n",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(path, []byte(existing), 0o600)
		if err := InstallCodex(path, l, false, false, &InstallResult{}); errs.From(err).Code != errs.Conflict {
			t.Errorf("%q: %v", existing, err)
		}
		if b, _ := os.ReadFile(path); string(b) != existing {
			t.Errorf("%q was changed", existing)
		}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(path, []byte("this is = = not toml"), 0o600)
	if err := InstallCodex(path, l, false, false, &InstallResult{}); err == nil {
		t.Error("invalid TOML was edited")
	}
}

func TestInstallPrunesBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.json")
	for i := 0; i < KeepBackups+3; i++ {
		os.WriteFile(path, []byte(fmt.Sprintf(`{"n":%d}`, i)), 0o600)
		l := Launch{Name: "icore", Command: "icore", Args: []string{"mcp", "serve", fmt.Sprint(i)}}
		if err := InstallJSON(path, l, false, true, &InstallResult{}); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := filepath.Glob(path + ".bak-*")
	if len(m) != KeepBackups {
		t.Errorf("%d backups kept, want %d", len(m), KeepBackups)
	}
}

func normJSON(t *testing.T, v string) any {
	t.Helper()
	var out any
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, v)
	}
	return out
}
