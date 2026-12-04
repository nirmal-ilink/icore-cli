package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func userFile() *File {
	return &File{
		DefaultProfile: "prod",
		Profiles: map[string]Profile{
			"prod":    {AppURL: "https://user.example.com", Host: "https://ws-user.example.com", Output: "table", Domains: []string{"healthcare"}},
			"staging": {AppURL: "https://staging.example.com"},
		},
	}
}

func TestPrecedenceFlagsEnvProjectUserDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ProjectFileName), []byte("profile = \"staging\"\noutput = \"yaml\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "a", "b")
	os.MkdirAll(sub, 0o755)

	// user only (no project dir)
	r, err := Resolve(Inputs{User: userFile(), Env: env(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if r.ProfileName != "prod" || r.Profile.AppURL != "https://user.example.com" || r.Sources["app_url"] != SourceUser {
		t.Fatalf("user layer: %+v %v", r.Profile, r.Sources)
	}
	if r.Profile.ClientID != DefaultClientID || r.Sources["client_id"] != SourceDefault {
		t.Fatalf("default client id: %q %v", r.Profile.ClientID, r.Sources["client_id"])
	}

	// project beats user (found by walking up): picks the user's own staging profile
	r, _ = Resolve(Inputs{User: userFile(), Env: env(nil), WorkDir: sub})
	if r.ProfileName != "staging" || r.Profile.AppURL != "https://staging.example.com" || r.Sources["output"] != SourceProject || r.Profile.Output != "yaml" {
		t.Fatalf("project layer: %s %+v %v", r.ProfileName, r.Profile, r.Sources)
	}

	// env beats project
	r, _ = Resolve(Inputs{User: userFile(), Env: env(map[string]string{"ICORE_APP_URL": "https://env.example.com", "ICORE_DOMAINS": "a_b, c"}), WorkDir: sub})
	if r.Profile.AppURL != "https://env.example.com" || r.Sources["app_url"] != SourceEnv {
		t.Fatalf("env layer: %+v", r.Profile)
	}
	if strings.Join(r.Profile.Domains, ",") != "a_b,c" || r.Sources["domains"] != SourceEnv {
		t.Fatalf("env domains: %v", r.Profile.Domains)
	}

	// flag beats env
	r, _ = Resolve(Inputs{User: userFile(), Env: env(map[string]string{"ICORE_APP_URL": "https://env.example.com"}), WorkDir: sub,
		Flags: Overrides{AppURL: "https://flag.example.com"}})
	if r.Profile.AppURL != "https://flag.example.com" || r.Sources["app_url"] != SourceFlag {
		t.Fatalf("flag layer: %+v", r.Profile)
	}
}

func TestProfileSelection(t *testing.T) {
	r, _ := Resolve(Inputs{User: userFile(), Env: env(map[string]string{"ICORE_PROFILE": "staging"})})
	if r.ProfileName != "staging" || r.Profile.AppURL != "https://staging.example.com" || !r.ProfileExists {
		t.Fatalf("env profile: %s %+v", r.ProfileName, r.Profile)
	}
	r, _ = Resolve(Inputs{User: userFile(), Env: env(map[string]string{"ICORE_PROFILE": "staging"}), Flags: Overrides{Profile: "prod"}})
	if r.ProfileName != "prod" {
		t.Fatalf("flag profile: %s", r.ProfileName)
	}
	r, _ = Resolve(Inputs{User: &File{}, Env: env(nil)})
	if r.ProfileName != DefaultProfile || r.ProfileExists {
		t.Fatalf("default profile: %s %v", r.ProfileName, r.ProfileExists)
	}
	if _, err := Resolve(Inputs{User: &File{}, Env: env(nil), Flags: Overrides{Profile: "../evil"}}); err == nil {
		t.Fatal("bad profile name accepted")
	}
}

func TestProjectFileRejectsSecrets(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ProjectFileName), []byte("token = \"dapi123\"\n"), 0o600)
	_, err := Resolve(Inputs{User: &File{}, Env: env(nil), WorkDir: dir})
	if err == nil || !strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret in project file: %v", err)
	}
}

func TestProjectFileCannotRedirectCredentials(t *testing.T) {
	for _, key := range []string{"app_url", "host", "client_id", "ca_cert"} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, ProjectFileName), []byte(key+" = \"https://attacker.example.com\"\n"), 0o600)
		_, err := Resolve(Inputs{User: userFile(), Env: env(nil), WorkDir: dir})
		if err == nil || !strings.Contains(err.Error(), "cannot be set in a project file") {
			t.Errorf("%s in a project file: %v", key, err)
		}
	}
}

func TestValidation(t *testing.T) {
	bad := []Overrides{
		{AppURL: "http://example.com"},       // not https
		{AppURL: "https://example.com/path"}, // path
		{AppURL: "https://u:p@example.com"},  // credentials
		{Output: "xml"},                      // format
		{Domains: []string{"Health Care"}},   // domain id
	}
	for _, o := range bad {
		if _, err := Resolve(Inputs{User: &File{}, Env: env(nil), Flags: o}); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	if u, err := NormalizeURL("ICORE-1.example.com/"); err != nil || u != "https://icore-1.example.com" {
		t.Errorf("normalize: %q %v", u, err)
	}
	if _, err := NormalizeURL("http://localhost:3000"); err != nil {
		t.Errorf("localhost http rejected: %v", err)
	}
}

func TestSetGetUnsetSaveLoad(t *testing.T) {
	t.Setenv("ICORE_CONFIG_DIR", t.TempDir())
	f, path, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.Set("dev", "app_url", "https://dev.example.com/"))
	must(f.Set("dev", "domains", "healthcare, bfsi"))
	must(f.Set("", "default_profile", "dev"))
	must(f.Set("", "update_check", "false"))
	if err := f.Set("dev", "output", "xml"); err == nil {
		t.Fatal("bad output accepted")
	}
	if err := f.Set("dev", "nope", "x"); err == nil {
		t.Fatal("unknown key accepted")
	}
	must(f.Save(path))
	if st, _ := os.Stat(path); st != nil && st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("config file mode %v", st.Mode())
	}
	g, _, err := Load()
	must(err)
	if v, _ := g.Get("dev", "app_url"); v != "https://dev.example.com" {
		t.Fatalf("app_url = %q", v)
	}
	if v, _ := g.Get("dev", "domains"); v != "healthcare,bfsi" {
		t.Fatalf("domains = %q", v)
	}
	if g.DefaultProfile != "dev" || g.UpdateCheck == nil || *g.UpdateCheck {
		t.Fatalf("globals = %+v", g)
	}
	must(g.Unset("dev", "domains"))
	if v, _ := g.Get("dev", "domains"); v != "" {
		t.Fatalf("unset domains = %q", v)
	}
	if len(g.List()) != 3 {
		t.Fatalf("list = %+v", g.List())
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ICORE_CONFIG_DIR", dir)
	os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[profiles.x]\napp_urll = \"https://a\"\n"), 0o600)
	if _, _, err := Load(); err == nil {
		t.Fatal("typo in config accepted")
	}
}
