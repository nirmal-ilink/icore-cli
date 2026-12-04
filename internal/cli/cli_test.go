package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv("ICORE_CONFIG_DIR", t.TempDir())
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	var out, errb bytes.Buffer
	code = Execute(context.Background(), args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestVersionJSON(t *testing.T) {
	code, out, _ := run(t, "version", "--json")
	if code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	for _, k := range []string{"version", "commit", "build_date", "go_version", "os", "arch"} {
		if _, ok := v[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	code, out, errOut := run(t, "frobnicate")
	if code != ExitUsage {
		t.Fatalf("exit %d, want %d", code, ExitUsage)
	}
	if out != "" {
		t.Fatalf("stdout must stay empty on error, got %q", out)
	}
	if !strings.Contains(errOut, "unknown command") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestBadFlagIsUsageErrorAsJSON(t *testing.T) {
	code, _, errOut := run(t, "version", "--json", "--nope")
	if code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
	var e struct {
		Error struct {
			Code     string `json:"code"`
			ExitCode int    `json:"exit_code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(errOut), &e); err != nil || e.Error.Code != "usage" || e.Error.ExitCode != ExitUsage {
		t.Fatalf("structured error = %q (%v)", errOut, err)
	}
}

func TestUninstallNeedsYesWhenNotInteractive(t *testing.T) {
	code, _, errOut := run(t, "uninstall")
	if code != ExitUsage || !strings.Contains(errOut, "--yes") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestUpgradeDryRunAgainstUnreachableMirrorIsNetworkError(t *testing.T) {
	t.Setenv("ICORE_RELEASES_URL", "http://127.0.0.1:1")
	code, _, _ := run(t, "upgrade", "--dry-run")
	if code != ExitNetwork {
		t.Fatalf("exit %d, want %d", code, ExitNetwork)
	}
}

func TestWithTokenStoresCredentialInFileStore(t *testing.T) {
	// The keychain path is checked live on CI runners (install-test); here the file store.
	t.Setenv("ICORE_CREDENTIAL_STORE", "file")
	cfg, state := t.TempDir(), t.TempDir()
	t.Setenv("ICORE_CONFIG_DIR", cfg)
	t.Setenv("ICORE_STATE_DIR", state)
	var out, errb bytes.Buffer
	in := strings.NewReader("eyJhbGciOiJub25lIn0.eyJleHAiOjQxMDI0NDQ4MDB9.x\n")
	if code := Execute(context.Background(), []string{"auth", "login", "--with-token", "--profile", "p1", "--host", "https://adb-1.0.azuredatabricks.net"}, in, &out, &errb); code != 0 {
		t.Fatalf("login exit %d: %s", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(state, "credentials.json")); err != nil {
		t.Fatalf("credential not stored: %v", err)
	}
}
