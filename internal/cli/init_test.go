package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeICORE answers /api/me and /api/domain-scope for one bearer token.
func fakeICORE(t *testing.T, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/me":
			json.NewEncoder(w).Encode(map[string]any{"apiVersion": 1, "email": "pat@example.com", "displayName": "Pat", "role": "Steward", "appVersion": "0.1.0"})
		case "/api/domain-scope":
			w.Write([]byte(`{"domains":[{"domain":"healthcare","entities":3,"connectors":2},{"domain":"bfsi","entities":1,"connectors":1}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInitWizardPromptsAndSaves(t *testing.T) {
	srv := fakeICORE(t, "tok")
	cfgDir := t.TempDir()
	t.Setenv("ICORE_CONFIG_DIR", cfgDir)
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	t.Setenv("ICORE_TOKEN", "tok")
	t.Setenv("ICORE_NO_UPDATE_NOTIFIER", "1")

	// Answers: profile, app URL, workspace URL, default domains.
	in := strings.NewReader("lab\n" + srv.URL + "\nhttps://adb-1.0.azuredatabricks.net\nhealthcare\n")
	var out, errb bytes.Buffer
	yes := true
	app := &App{Stdin: in, Stdout: &out, Stderr: &errb, interactive: &yes}
	root := NewRootCmd(app)
	root.SetArgs([]string{"init", "--no-login", "--json"})
	if err := root.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("init: %v\nstderr: %s", err, errb.String())
	}
	var res initResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if res.Profile != "lab" || res.AppURL != srv.URL || res.Host != "https://adb-1.0.azuredatabricks.net" ||
		!res.SignedIn || res.Role != "Steward" || strings.Join(res.Domains, ",") != "healthcare" || !res.Default {
		t.Fatalf("result %+v", res)
	}
	for _, prompt := range []string{"Profile name", "iCORE app URL", "Databricks workspace URL", "Domains in this iCORE: healthcare, bfsi", "Default domains"} {
		if !strings.Contains(errb.String(), prompt) {
			t.Errorf("missing prompt %q in:\n%s", prompt, errb.String())
		}
	}
	b, _ := os.ReadFile(filepath.Join(cfgDir, "config.toml"))
	for _, want := range []string{`default_profile = "lab"`, `[profiles.lab]`, `domains = ["healthcare"]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("config.toml lacks %q:\n%s", want, b)
		}
	}
	if strings.Contains(string(b), "tok") {
		t.Fatal("a token was written to config.toml")
	}
}

func TestInitNonInteractiveNeedsAppURL(t *testing.T) {
	code, _, errOut := run(t, "init", "--yes")
	if code != ExitUsage || !strings.Contains(errOut, "--app-url") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestAuthStatusNotSignedInExits3(t *testing.T) {
	t.Setenv("ICORE_TOKEN", "")
	t.Setenv("ICORE_CREDENTIAL_STORE", "file")
	code, _, errOut := run(t, "auth", "status", "--app-url", "https://icore-1.0.azure.databricksapps.com")
	if code != ExitAuth || !strings.Contains(errOut, "icore auth login") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestAuthStatusAgainstFakeICORE(t *testing.T) {
	srv := fakeICORE(t, "tok")
	t.Setenv("ICORE_TOKEN", "tok")
	code, out, errOut := run(t, "auth", "status", "--app-url", srv.URL, "--json")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var st statusResult
	json.Unmarshal([]byte(out), &st)
	if st.Email != "pat@example.com" || st.Role != "Steward" || st.Method != "env-token" {
		t.Fatalf("%+v", st)
	}
	t.Setenv("ICORE_TOKEN", "wrong")
	if code, _, _ := run(t, "auth", "status", "--app-url", srv.URL); code != ExitAuth {
		t.Fatalf("rejected token exit %d", code)
	}
}

func TestWithTokenRejectsPAT(t *testing.T) {
	t.Setenv("ICORE_CREDENTIAL_STORE", "file")
	var out, errb bytes.Buffer
	t.Setenv("ICORE_CONFIG_DIR", t.TempDir())
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	code := Execute(context.Background(), []string{"auth", "login", "--with-token", "--host", "https://adb-1.0.azuredatabricks.net"},
		strings.NewReader("da"+"pi"+strings.Repeat("0a1b", 4)+"\n"), &out, &errb)
	if code != ExitUsage || !strings.Contains(errb.String(), "personal access token") {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
}
