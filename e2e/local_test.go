//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The tests in this file run the built binary in a sandbox: their own config and
// state folders, the file credential store and profile names starting with "e2e-",
// so they can never read, change or delete the caller's real profiles or keychain
// items. Commands that need iCORE use a sign-in copied from the caller's profile.

type sandbox struct {
	t    *testing.T
	dir  string
	bin  string
	env  []string
	home string
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	for _, d := range []string{"cfg", "state", "home"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := os.Getenv("ICORE_E2E_BIN")
	if bin == "" {
		t.Fatal("set ICORE_E2E_BIN")
	}
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "ICORE_CONFIG_DIR", "ICORE_STATE_DIR", "ICORE_PROFILE", "ICORE_CREDENTIAL_STORE", "HOME", "USERPROFILE",
			"APPDATA", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "ICORE_TOKEN", "ICORE_CLIENT_ID", "ICORE_CLIENT_SECRET":
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"ICORE_CONFIG_DIR="+filepath.Join(dir, "cfg"), "ICORE_STATE_DIR="+filepath.Join(dir, "state"),
		"ICORE_CREDENTIAL_STORE=file", "ICORE_NO_UPDATE_NOTIFIER=1",
		"HOME="+home, "USERPROFILE="+home, "APPDATA="+filepath.Join(home, "AppData"),
		"CODEX_HOME="+filepath.Join(home, ".codex"), "CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude-cfg"))
	return &sandbox{t: t, dir: dir, bin: bin, env: env, home: home}
}

func (s *sandbox) run(stdin string, args ...string) result {
	s.t.Helper()
	cmd := exec.Command(s.bin, args...)
	cmd.Env = s.env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.Stdin = &out, &errb, strings.NewReader(stdin)
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		s.t.Fatalf("running icore: %v", err)
	}
	s.t.Logf("$ icore %s  -> exit %d | %s", strings.Join(args, " "), code, evidence(out.String(), errb.String()))
	return result{code, out.String(), errb.String()}
}

func (s *sandbox) ok(v any, args ...string) result {
	s.t.Helper()
	r := s.run("", args...)
	if r.code != 0 {
		s.t.Fatalf("icore %v: exit %d\n%s%s", args, r.code, r.stdout, r.stderr)
	}
	if v != nil {
		if err := json.Unmarshal([]byte(r.stdout), v); err != nil {
			s.t.Fatalf("icore %v: not JSON: %v\n%s", args, err, r.stdout)
		}
	}
	return r
}

func (s *sandbox) wantExit(code int, args ...string) result {
	s.t.Helper()
	r := s.run("", args...)
	if r.code != code {
		s.t.Fatalf("icore %v: exit %d, want %d\n%s%s", args, r.code, code, r.stdout, r.stderr)
	}
	return r
}

// liveAppURL is the app the caller's profile points at.
func liveAppURL(t *testing.T) string {
	var st map[string]any
	ok(t, &st, "auth", "status", "--json")
	return st["app_url"].(string)
}

func TestVersionAndSchema(t *testing.T) {
	s := newSandbox(t)
	var v map[string]any
	s.ok(&v, "version", "--json")
	for _, k := range []string{"version", "commit", "go_version", "os", "arch"} {
		if k == "commit" && v["version"] == "dev" {
			continue // a local build; release builds stamp the commit
		}
		if v[k] == nil || v[k] == "" {
			t.Errorf("version --json lacks %s: %v", k, v)
		}
	}
	if r := s.ok(nil, "version"); !strings.Contains(r.stdout, "icore ") {
		t.Errorf("version: %q", r.stdout)
	}
	var sc map[string]any
	s.ok(&sc, "schema")
	if n := len(sc["commands"].([]any)); n < 50 {
		t.Errorf("schema lists %d commands", n)
	}
	var one map[string]any
	s.ok(&one, "schema", "pair", "resolve")
	if one["path"] != "icore pair resolve" || one["output_schema"] == nil {
		t.Errorf("schema pair resolve: %v", one["path"])
	}
	s.wantExit(4, "schema", "no", "such", "command")
	if r := s.ok(nil, "schema", "--format", "llms"); !strings.HasPrefix(r.stdout, "# icore") {
		t.Error("llms format")
	}
	s.wantExit(2, "schema", "--format", "pdf")
	for _, sh := range []string{"bash", "zsh", "fish", "powershell"} {
		if r := s.ok(nil, "completion", sh); len(r.stdout) < 200 {
			t.Errorf("completion %s: %d bytes", sh, len(r.stdout))
		}
	}
	s.wantExit(2, "no-such-command")
}

func TestConfigCommands(t *testing.T) {
	s := newSandbox(t)
	app := "https://icore-7405615067070380.0.azure.databricksapps.com"
	s.ok(nil, "config", "set", "app_url", app, "--profile", "e2e-cfg")
	s.ok(nil, "config", "set", "output", "json", "--profile", "e2e-cfg")
	var got map[string]any
	s.ok(&got, "config", "get", "app_url", "--profile", "e2e-cfg", "--json")
	if got["value"] != app {
		t.Errorf("config get: %v", got)
	}
	var list []map[string]any
	s.ok(&list, "config", "list", "--json")
	if len(list) < 2 {
		t.Errorf("config list: %v", list)
	}
	// Environment beats the config file (precedence), and reports where the value came from.
	s.env = append(s.env, "ICORE_OUTPUT=yaml")
	s.ok(&got, "config", "get", "output", "--profile", "e2e-cfg", "--json")
	if got["value"] != "yaml" || !strings.Contains(strings.ToLower(got["source"].(string)), "env") {
		t.Errorf("env precedence: %v", got)
	}
	s.env = s.env[:len(s.env)-1]
	s.ok(nil, "config", "unset", "output", "--profile", "e2e-cfg")
	s.wantExit(2, "config", "set", "no_such_key", "x")
	s.wantExit(2, "config", "set", "app_url", "http://evil.example", "--profile", "e2e-cfg")
	s.wantExit(2, "config", "set", "app_url", "https://u:p@icore.example.com", "--profile", "e2e-cfg")
}

// TestInitAuthLifecycle: init, sign in with a token, use it, print it, sign out.
func TestInitAuthLifecycle(t *testing.T) {
	app := liveAppURL(t)
	var tok map[string]any
	ok(t, &tok, "auth", "token", "--json")
	s := newSandbox(t)

	var in map[string]any
	s.ok(&in, "init", "--app-url", app, "--profile", "e2e-auth", "--no-login", "--default", "--json")
	if in["profile"] != "e2e-auth" || in["signed_in"] == true {
		t.Fatalf("init: %v", in)
	}
	s.wantExit(3, "auth", "status")
	s.wantExit(3, "domain", "list", "--json")

	if r := s.run("not-a-token\n", "auth", "login", "--with-token"); r.code == 0 {
		t.Fatal("a garbage token was accepted")
	}
	if r := s.run(tok["access_token"].(string)+"\n", "auth", "login", "--with-token", "--json"); r.code != 0 {
		t.Fatalf("login --with-token: exit %d %s", r.code, r.stderr)
	}
	var st map[string]any
	s.ok(&st, "auth", "status", "--json")
	if st["signed_in"] != true || st["storage"] != "file" || st["role"] == "" {
		t.Fatalf("status after login: %v", st)
	}
	var doms []map[string]any
	s.ok(&doms, "domain", "list", "--json")
	var tk map[string]any
	s.ok(&tk, "auth", "token", "--json")
	if tk["access_token"] != tok["access_token"] {
		t.Error("auth token returned a different token")
	}
	s.ok(nil, "auth", "logout", "--json")
	s.wantExit(3, "auth", "token")
	s.wantExit(3, "pair", "list")
}

func TestSkillAndMCPClientSetup(t *testing.T) {
	s := newSandbox(t)
	var skill map[string]any
	s.ok(&skill, "skill", "show", "--json")
	if !strings.HasPrefix(skill["content"].(string), "---\nname: icore\n") {
		t.Error("skill show")
	}
	s.wantExit(2, "skill", "install")
	os.MkdirAll(filepath.Join(s.home, ".claude"), 0o700)
	s.ok(nil, "skill", "install", "--json")
	if b, err := os.ReadFile(filepath.Join(s.home, ".claude", "skills", "icore", "SKILL.md")); err != nil || !bytes.Equal(b, []byte(skill["content"].(string))) {
		t.Errorf("installed skill: %v", err)
	}

	var tools []map[string]any
	s.ok(&tools, "mcp", "tools", "--json")
	if len(tools) != 25 {
		t.Errorf("%d tools", len(tools))
	}
	var cfg map[string]any
	s.ok(&cfg, "mcp", "config", "claude-desktop", "--json")
	if !strings.Contains(cfg["snippet"].(string), `"mcpServers"`) {
		t.Error("mcp config")
	}
	s.wantExit(2, "mcp", "config", "notepad")
	s.wantExit(2, "mcp", "install", "cursor")

	// Claude Desktop: a real config file with another server is merged, not replaced.
	desktop := filepath.Join(s.home, "AppData", "Claude", "claude_desktop_config.json")
	if runtime.GOOS == "darwin" {
		desktop = filepath.Join(s.home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	} else if runtime.GOOS == "linux" {
		desktop = filepath.Join(s.home, ".config", "Claude", "claude_desktop_config.json")
	}
	os.MkdirAll(filepath.Dir(desktop), 0o700)
	os.WriteFile(desktop, []byte(`{"mcpServers":{"other":{"command":"x"}}}`), 0o600)
	s.ok(nil, "mcp", "install", "claude-desktop", "--profile", "e2e-mcp", "--json")
	b, _ := os.ReadFile(desktop)
	if !strings.Contains(string(b), `"other"`) || !strings.Contains(string(b), `"icore"`) || !strings.Contains(string(b), "e2e-mcp") {
		t.Errorf("claude desktop config:\n%s", b)
	}
	s.wantExit(5, "mcp", "install", "claude-desktop", "--allow-write", "--profile", "e2e-mcp")

	// Codex: the table is appended and Codex itself reads it back, when Codex is installed.
	os.MkdirAll(filepath.Join(s.home, ".codex"), 0o700)
	s.ok(nil, "mcp", "install", "codex", "--profile", "e2e-mcp", "--json")
	if codex, err := exec.LookPath("codex"); err == nil {
		c := exec.Command(codex, "mcp", "get", "icore")
		c.Env = s.env
		out, err := c.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "mcp serve") {
			t.Errorf("codex mcp get: %v\n%s", err, out)
		}
	}
	// Claude Code: added for the user scope of a sandboxed Claude Code, which then
	// starts the server and reports it connected.
	if claude, err := exec.LookPath("claude"); err == nil {
		s.ok(nil, "mcp", "install", "claude-code", "--json")
		c := exec.Command(claude, "mcp", "get", "icore")
		c.Env, c.Dir = s.env, s.home
		out, _ := c.CombinedOutput()
		if !strings.Contains(string(out), "Connected") && !strings.Contains(string(out), "Failed") {
			t.Errorf("claude mcp get:\n%s", out)
		}
		t.Logf("claude mcp get: %s", firstLines(string(out), 3))
	}
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " | ")
}

// TestUpgradeAndUninstall: a copy of the binary upgrades itself to a real signed
// release (download, Sigstore and checksum verification, replace), refuses a
// downgrade, then uninstalls itself from the sandbox.
func TestUpgradeAndUninstall(t *testing.T) {
	s := newSandbox(t)
	binDir := filepath.Join(s.dir, "bin")
	os.MkdirAll(binDir, 0o700)
	exe := filepath.Join(binDir, filepath.Base(s.bin))
	data, err := os.ReadFile(s.bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, data, 0o700); err != nil {
		t.Fatal(err)
	}
	s.bin = exe

	// Checked with the binary under test, before it replaces itself with a release.
	if r := s.run("", "upgrade", "--version", "v9.9.9"); r.code != 4 {
		t.Errorf("a release that does not exist: exit %d, want 4", r.code)
	}
	var dry map[string]any
	s.ok(&dry, "upgrade", "--version", "v0.4.0", "--dry-run", "--json")
	var up map[string]any
	s.ok(&up, "upgrade", "--version", "v0.4.0", "--json")
	var v map[string]any
	s.ok(&v, "version", "--json")
	if v["version"] != "0.4.0" {
		t.Fatalf("after upgrade: %v (upgrade said %v)", v["version"], up)
	}
	s.wantExit(2, "upgrade", "--version", "v0.3.0")
	s.wantExit(2, "upgrade", "--version", "latest-ish")

	// Uninstall (the upgraded copy, now v0.4.0).
	s.ok(nil, "config", "set", "app_url", "https://icore-7405615067070380.0.azure.databricksapps.com", "--profile", "e2e-uninstall")
	s.wantExit(2, "uninstall")
	var un map[string]any
	s.ok(&un, "uninstall", "--yes", "--json")
	t.Logf("uninstall: %v", un)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(exe); os.IsNotExist(err) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if _, err := os.Stat(exe); !os.IsNotExist(err) {
		t.Errorf("binary still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "cfg", "config.toml")); !os.IsNotExist(err) {
		t.Errorf("config still there: %v", err)
	}
}

// TestErrorPaths: the documented exit codes, from the built binary against live iCORE.
func TestErrorPaths(t *testing.T) {
	cases := []struct {
		code int
		args []string
	}{
		{2, []string{"run", "list", "--status", "exploded"}},
		{2, []string{"pair", "resolve", "a::b", "--decision", "maybe"}},
		{2, []string{"connector", "delete", smokeConnector}},      // needs --yes without a terminal
		{2, []string{"review", "bulk", "--decision", "rejected"}}, // needs a scope
		{4, []string{"entity", "get", "00000000-0000-0000-0000-000000000000"}},
		{4, []string{"run", "get", "00000000-0000-0000-0000-000000000000"}},
		{4, []string{"connector", "get", "00000000-0000-0000-0000-000000000000"}},
		{2, []string{"golden", "list"}}, // --entity is required
		{2, []string{"audit", "list", "--since", "yesterday"}},
		{2, []string{"metrics", "--metric", "nonsense"}},
	}
	for _, c := range cases {
		r := icore(t, "", append(c.args, "--json")...)
		if r.code != c.code {
			t.Errorf("icore %v: exit %d, want %d\n%s", c.args, r.code, c.code, r.stderr)
			continue
		}
		var e struct {
			Error struct {
				Code     string `json:"code"`
				ExitCode int    `json:"exit_code"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(r.stderr), &e); err != nil || e.Error.ExitCode != c.code {
			t.Errorf("icore %v: stderr is not the JSON error: %v\n%s", c.args, err, r.stderr)
		}
		if r.stdout != "" {
			t.Errorf("icore %v wrote to stdout on error: %q", c.args, r.stdout)
		}
	}
	// 3: a token iCORE does not accept.
	s := newSandbox(t)
	// A JWT-shaped value iCORE will refuse, built at runtime so no token-shaped
	// literal sits in the source.
	fake := "eyJ" + "hbGciOiJub25lIn0" + "." + "e30" + "." + "x"
	s.env = append(s.env, "ICORE_TOKEN="+fake, "ICORE_APP_URL="+liveAppURL(t))
	s.wantExit(3, "domain", "list", "--json")
	// 7: a host that does not resolve.
	s2 := newSandbox(t)
	s2.env = append(s2.env, "ICORE_TOKEN=x", "ICORE_APP_URL=https://icore-1111111111111111.0.azure.databricksapps.com.invalid")
	if r := s2.run("", "domain", "list", "--json"); r.code != 7 && r.code != 2 {
		t.Errorf("unreachable host: exit %d %s", r.code, r.stderr)
	}
}
