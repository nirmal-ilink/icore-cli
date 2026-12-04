package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeWorkspace serves OAuth discovery and a token endpoint.
func fakeWorkspace(t *testing.T, onToken func(r *http.Request) (int, string)) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oidc/.well-known/oauth-authorization-server":
			json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": srv.URL + "/oidc/v1/authorize",
				"token_endpoint":         srv.URL + "/oidc/v1/token",
			})
		case "/oidc/v1/token":
			r.ParseForm()
			code, body := onToken(r)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFileStoreRoundTripAndPermissions(t *testing.T) {
	s := &fileStore{path: filepath.Join(t.TempDir(), "credentials.json")}
	if _, err := s.Get("p"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty get: %v", err)
	}
	c := &Credential{Kind: KindOAuth, AccessToken: "a", RefreshToken: "r", Host: "https://h"}
	if err := s.Set("p", c); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("p")
	if err != nil || got.AccessToken != "a" || got.RefreshToken != "r" {
		t.Fatalf("%+v %v", got, err)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(s.path)
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", st.Mode())
		}
	}
	if err := s.Delete("p"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Fatal("file left behind after last delete")
	}
}

func TestResolveOrder(t *testing.T) {
	store := &fileStore{path: filepath.Join(t.TempDir(), "c.json")}
	store.Set("p", &Credential{Kind: KindOAuth, AccessToken: "stored", Host: "https://h"})
	s, err := Resolve("p", "https://h", Env{Token: "envtok"}, store, http.DefaultClient)
	if err != nil || s.Method != MethodEnvToken {
		t.Fatalf("env token first: %v %v", s, err)
	}
	s, err = Resolve("p", "https://adb-1.0.azuredatabricks.net", Env{ClientID: "id", ClientSecret: "sec"}, store, http.DefaultClient)
	if err != nil || s.Method != MethodM2M {
		t.Fatalf("m2m second: %v", err)
	}
	if _, err := Resolve("p", "https://h", Env{ClientID: "id"}, store, http.DefaultClient); err == nil {
		t.Fatal("half-set service principal accepted")
	}
	s, err = Resolve("p", "", Env{}, store, http.DefaultClient)
	if err != nil || s.Method != MethodStored || s.Host != "https://h" {
		t.Fatalf("stored last: %+v %v", s, err)
	}
	if _, err := Resolve("other", "", Env{}, store, http.DefaultClient); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("missing profile: %v", err)
	}
}

func TestStoredTokenRefreshesAndPersists(t *testing.T) {
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	var refreshes atomic.Int32
	ws := fakeWorkspace(t, func(r *http.Request) (int, string) {
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "r1" || r.Form.Get("client_id") != "databricks-cli" {
			return 400, `{"error":"invalid_grant"}`
		}
		refreshes.Add(1)
		return 200, `{"access_token":"a2","refresh_token":"r2","token_type":"Bearer","expires_in":3600}`
	})
	store := &fileStore{path: filepath.Join(t.TempDir(), "c.json")}
	store.Set("p", &Credential{Kind: KindOAuth, AccessToken: "a1", RefreshToken: "r1", Expiry: time.Now().Add(-time.Minute), Host: ws.URL, ClientID: "databricks-cli"})
	s, err := Resolve("p", ws.URL, Env{}, store, ws.Client())
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.Token(context.Background())
	if err != nil || tok != "a2" || refreshes.Load() != 1 {
		t.Fatalf("token %q err %v refreshes %d", tok, err, refreshes.Load())
	}
	saved, _ := store.Get("p")
	if saved.AccessToken != "a2" || saved.RefreshToken != "r2" || time.Until(saved.Expiry) < 50*time.Minute {
		t.Fatalf("not persisted: %+v", saved)
	}
	// Fresh token: no second refresh.
	if tok, _ := s.Token(context.Background()); tok != "a2" || refreshes.Load() != 1 {
		t.Fatal("refreshed a fresh token")
	}
}

func TestExpiredPastedTokenAsksForLogin(t *testing.T) {
	store := &fileStore{path: filepath.Join(t.TempDir(), "c.json")}
	store.Set("p", &Credential{Kind: KindToken, AccessToken: "a", Expiry: time.Now().Add(-time.Hour), Host: "https://h"})
	s, _ := Resolve("p", "", Env{}, store, http.DefaultClient)
	if _, err := s.Token(context.Background()); err == nil || !strings.Contains(err.Error(), "icore auth login") {
		t.Fatalf("expected login hint, got %v", err)
	}
}

func TestClientCredentials(t *testing.T) {
	ws := fakeWorkspace(t, func(r *http.Request) (int, string) {
		id, sec, ok := r.BasicAuth()
		if !ok || id != "sp-id" || sec != "sp-secret" || r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("scope") != "all-apis" {
			return 401, `{"error":"invalid_client","error_description":"bad secret"}`
		}
		return 200, `{"access_token":"m2m","expires_in":3600}`
	})
	s, _ := Resolve("p", ws.URL, Env{ClientID: "sp-id", ClientSecret: "sp-secret"}, nil, ws.Client())
	tok, err := s.Token(context.Background())
	if err != nil || tok != "m2m" {
		t.Fatalf("%q %v", tok, err)
	}
	s2, _ := Resolve("p", ws.URL, Env{ClientID: "sp-id", ClientSecret: "wrong"}, nil, ws.Client())
	if _, err := s2.Token(context.Background()); err == nil || !strings.Contains(err.Error(), "bad secret") {
		t.Fatalf("bad secret: %v", err)
	}
}

func TestLoginWithPastedRedirectURL(t *testing.T) {
	var gotVerifier string
	ws := fakeWorkspace(t, func(r *http.Request) (int, string) {
		gotVerifier = r.Form.Get("code_verifier")
		if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "the-code" || r.Form.Get("redirect_uri") != fmt.Sprintf("http://localhost:%d", RedirectPort) {
			return 400, `{"error":"invalid_grant"}`
		}
		return 200, `{"access_token":"at","refresh_token":"rt","expires_in":3600}`
	})
	// The user pastes the redirect URL; state must match what Login generated, so
	// capture it from the printed authorize URL first.
	pr, pw := ioPipe()
	out := &lineCapture{}
	done := make(chan struct{})
	var cred *Credential
	var err error
	go func() {
		cred, err = Login(context.Background(), LoginOptions{Host: ws.URL, ClientID: "databricks-cli", HTTP: ws.Client(), NoBrowser: true, In: pr, Out: out, Timeout: 10 * time.Second})
		close(done)
	}()
	state := out.waitState(t)
	fmt.Fprintf(pw, "http://localhost:%d/?code=the-code&state=%s\n", RedirectPort, state)
	<-done
	if err != nil || cred.AccessToken != "at" || cred.RefreshToken != "rt" || cred.Kind != KindOAuth {
		t.Fatalf("%+v %v", cred, err)
	}
	if len(gotVerifier) < 43 {
		t.Fatalf("PKCE verifier missing: %q", gotVerifier)
	}
}

func TestLoginRejectsStateMismatch(t *testing.T) {
	ws := fakeWorkspace(t, func(*http.Request) (int, string) { return 200, `{"access_token":"at"}` })
	pr, pw := ioPipe()
	out := &lineCapture{}
	done := make(chan error)
	go func() {
		_, err := Login(context.Background(), LoginOptions{Host: ws.URL, ClientID: "c", HTTP: ws.Client(), NoBrowser: true, In: pr, Out: out, Timeout: 10 * time.Second})
		done <- err
	}()
	out.waitState(t)
	fmt.Fprintf(pw, "http://localhost:%d/?code=x&state=forged\n", RedirectPort)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "state") {
		t.Fatalf("state mismatch accepted: %v", err)
	}
}

func TestJWTExpiry(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"exp":1893456000}`))
	if got := JWTExpiry("h." + payload + ".s"); got.Unix() != 1893456000 {
		t.Fatalf("exp %v", got)
	}
	if !JWTExpiry("not-a-jwt").IsZero() {
		t.Fatal("non-JWT should give zero")
	}
}

func TestDiscoverHost(t *testing.T) {
	// Azure app URLs carry the workspace id: derived without any network call.
	h, derived, err := DiscoverHost(context.Background(), &http.Client{Timeout: time.Second}, "https://icore-7405615067070380.0.azure.databricksapps.com")
	if err != nil || !derived || h != "https://adb-7405615067070380.0.azuredatabricks.net" {
		t.Fatalf("azure: %q %v %v", h, derived, err)
	}
	// Otherwise the sign-in redirect is read, and reported as not derived (needs confirmation).
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://dbc-1234.cloud.databricks.com/oidc/login", http.StatusFound)
	}))
	defer redir.Close()
	h, derived, err = DiscoverHost(context.Background(), redir.Client(), redir.URL)
	if err != nil || derived || h != "https://dbc-1234.cloud.databricks.com" {
		t.Fatalf("redirect: %q %v %v", h, derived, err)
	}
	// A redirect to a non-Databricks host is ignored.
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://login.attacker.example/oidc", http.StatusFound)
	}))
	defer evil.Close()
	if h, _, err := DiscoverHost(context.Background(), evil.Client(), evil.URL); err == nil {
		t.Fatalf("attacker redirect accepted: %q", h)
	}
}

func TestCheckWorkspaceHost(t *testing.T) {
	for _, ok := range []string{"https://adb-1.0.azuredatabricks.net", "https://dbc-1.cloud.databricks.com", "http://127.0.0.1:9"} {
		if err := CheckWorkspaceHost(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"https://evil.example", "http://adb-1.0.azuredatabricks.net", "https://azuredatabricks.net.evil.example"} {
		if err := CheckWorkspaceHost(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestLoopbackIgnoresForgedCallbacks(t *testing.T) {
	ws := fakeWorkspace(t, func(r *http.Request) (int, string) {
		return 200, `{"access_token":"at","refresh_token":"rt","expires_in":3600}`
	})
	out := &lineCapture{}
	var opened string
	done := make(chan error, 1)
	go func() {
		_, err := Login(context.Background(), LoginOptions{Host: ws.URL, ClientID: "c", HTTP: ws.Client(), Out: out, Timeout: 10 * time.Second,
			OpenBrowser: func(u string) error { opened = u; return nil }})
		done <- err
	}()
	state := out.waitState(t)
	cb := fmt.Sprintf("http://127.0.0.1:%d/", RedirectPort)
	// A web page's forged requests: wrong state, and an error with no state.
	for _, q := range []string{"?code=x&state=forged", "?error=access_denied"} {
		res, err := http.Get(cb + q)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("forged callback %s got %d", q, res.StatusCode)
		}
	}
	select {
	case err := <-done:
		t.Fatalf("a forged callback ended the sign-in: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	res, err := http.Get(cb + "?code=real&state=" + state)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if err := <-done; err != nil {
		t.Fatalf("real callback failed: %v", err)
	}
	if !strings.HasPrefix(opened, ws.URL+"/oidc/v1/authorize?") {
		t.Fatalf("opened %q", opened)
	}
}

func TestPrintableStripsControlCharacters(t *testing.T) {
	if got := Printable("bad\x1b[31mred\x07\r\x9b2J ok\nline"); got != "bad[31mred2J ok\nline" {
		t.Fatalf("%q", got)
	}
}

func TestConcurrentRefreshUsesOneRefreshToken(t *testing.T) {
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	var refreshes atomic.Int32
	ws := fakeWorkspace(t, func(r *http.Request) (int, string) {
		// Single-use refresh tokens: only r1 works, and only once.
		if r.Form.Get("refresh_token") != "r1" || refreshes.Add(1) > 1 {
			return 400, `{"error":"invalid_grant","error_description":"refresh token already used"}`
		}
		time.Sleep(200 * time.Millisecond)
		return 200, `{"access_token":"a2","refresh_token":"r2","expires_in":3600}`
	})
	store := &fileStore{path: filepath.Join(t.TempDir(), "c.json")}
	store.Set("p", &Credential{Kind: KindOAuth, AccessToken: "a1", RefreshToken: "r1", Expiry: time.Now().Add(-time.Minute), Host: ws.URL, ClientID: "databricks-cli"})
	// Two independent sources = two icore processes sharing the store.
	errs := make(chan error, 2)
	toks := make(chan string, 2)
	for i := 0; i < 2; i++ {
		go func() {
			s, _ := Resolve("p", ws.URL, Env{}, store, ws.Client())
			tok, err := s.Token(context.Background())
			toks <- tok
			errs <- err
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("a concurrent refresh failed: %v", err)
		}
		if tok := <-toks; tok != "a2" {
			t.Fatalf("token %q", tok)
		}
	}
	if refreshes.Load() != 1 {
		t.Fatalf("refreshed %d times", refreshes.Load())
	}
}

func TestPrintableDropsInvisibleFormatCharacters(t *testing.T) {
	in := "safe\u202etxt.exe\u200b\u2028end\u2066"
	if got := Printable(in); got != "safetxt.exeend" {
		t.Fatalf("Printable(%q) = %q", in, got)
	}
}

func TestStillStoredNoticesSignOut(t *testing.T) {
	store := &fileStore{path: filepath.Join(t.TempDir(), "c.json")}
	store.Set("p", &Credential{Kind: KindOAuth, AccessToken: "stored", Host: "https://h"})
	s, err := Resolve("p", "", Env{}, store, http.DefaultClient)
	if err != nil || s.StillStored() != nil {
		t.Fatalf("signed in: %v %v", err, s.StillStored())
	}
	store.Delete("p")
	if s.StillStored() == nil {
		t.Error("a deleted sign-in still counts")
	}
	env, _ := Resolve("p", "", Env{Token: "envtok"}, store, http.DefaultClient)
	if env.StillStored() != nil {
		t.Error("an environment token has nothing stored to lose")
	}
}
