// Package config loads, resolves and saves icore settings.
//
// Precedence, strongest first:
//
//	flags  >  ICORE_* environment variables  >  project file (.icore.toml)  >  user config (profile)  >  defaults
//
// The user config lives at <config dir>/config.toml and holds named profiles. A project
// file is found by walking up from the working directory; it may pick a profile and
// override non-secret settings, never credentials. Secrets never live in either file:
// tokens go to the OS keychain (see package auth).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
)

// DefaultProfile is used when nothing else names a profile.
const DefaultProfile = "default"

// DefaultClientID is the public OAuth client that Databricks provisions in every
// workspace for its own CLI and SDKs; it needs no secret. A dedicated iCORE client can
// replace it per profile (client_id) once registered.
const DefaultClientID = "databricks-cli"

// ProjectFileName is the per-project settings file.
const ProjectFileName = ".icore.toml"

// Output formats.
var OutputFormats = []string{"table", "json", "yaml", "jsonl"}

// Profile holds the settings of one iCORE environment.
type Profile struct {
	AppURL   string   `toml:"app_url,omitempty"`
	Host     string   `toml:"host,omitempty"`
	ClientID string   `toml:"client_id,omitempty"`
	Domains  []string `toml:"domains,omitempty"`
	Output   string   `toml:"output,omitempty"`
	CACert   string   `toml:"ca_cert,omitempty"`
}

// File is the user config file.
type File struct {
	DefaultProfile string             `toml:"default_profile,omitempty"`
	UpdateCheck    *bool              `toml:"update_check,omitempty"`
	Profiles       map[string]Profile `toml:"profiles,omitempty"`
}

// projectFile is .icore.toml. It can pick one of the user's own profiles and set
// presentation defaults, nothing that decides where credentials are sent or which
// certificates are trusted: a project file arrives with a cloned repository, so
// letting it set app_url, host, client_id or ca_cert would let that repository
// redirect the user's token.
type projectFile struct {
	Profile string   `toml:"profile"`
	Domains []string `toml:"domains"`
	Output  string   `toml:"output"`
}

// projectForbidden are profile keys a project file may not set.
var projectForbidden = map[string]bool{"app_url": true, "host": true, "client_id": true, "ca_cert": true}

func (p *projectFile) settings() Profile {
	return Profile{Domains: p.Domains, Output: p.Output}
}

// Path returns the user config file path.
func Path() (string, error) {
	dir, err := paths.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// Load reads the user config; a missing file is an empty config.
func Load() (*File, string, error) {
	p, err := Path()
	if err != nil {
		return nil, "", err
	}
	f := &File{}
	b, err := os.ReadFile(p) // #nosec G304 -- icore's own config path
	if errors.Is(err, os.ErrNotExist) {
		return f, p, nil
	}
	if err != nil {
		return nil, p, err
	}
	md, err := toml.Decode(string(b), f)
	if err != nil {
		return nil, p, fmt.Errorf("%s: %w", p, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return nil, p, fmt.Errorf("%s: unknown setting %q", p, undecoded[0].String())
	}
	return f, p, nil
}

// Save writes the user config atomically with owner-only permissions.
func (f *File) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("# icore configuration. Edit with `icore config set`. No secrets are stored here.\n")
	if err := toml.NewEncoder(&buf).Encode(f); err != nil {
		return err
	}
	return writeAtomic(path, buf.Bytes())
}

// writeAtomic writes a new temp file (never an existing one or a link) and renames it.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// FindProjectFile walks up from dir looking for .icore.toml.
func FindProjectFile(dir string) string {
	for {
		p := filepath.Join(dir, ProjectFileName)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func loadProject(path string) (*projectFile, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- .icore.toml found by walking up; parsed strictly, never executed
	if err != nil {
		return nil, err
	}
	pf := &projectFile{}
	md, err := toml.Decode(string(b), pf)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		key := undecoded[0].String()
		if projectForbidden[key] {
			return nil, fmt.Errorf("%s: %q cannot be set in a project file (it decides where your credentials go); set it in your own config with icore config set, or pick a profile with profile = \"<name>\"", path, key)
		}
		if looksSecret(key) {
			return nil, fmt.Errorf("%s: %q looks like a secret; project files must not hold credentials (use `icore auth login` or ICORE_CLIENT_SECRET)", path, key)
		}
		return nil, fmt.Errorf("%s: unknown setting %q", path, key)
	}
	return pf, nil
}

func looksSecret(key string) bool {
	k := strings.ToLower(key)
	for _, s := range []string{"token", "secret", "password", "key"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// Source says where a resolved value came from.
type Source string

const (
	SourceFlag    Source = "flag"
	SourceEnv     Source = "env"
	SourceProject Source = "project"
	SourceUser    Source = "user"
	SourceDefault Source = "default"
)

// Inputs are the raw layers to resolve. Flags holds only flags the user set.
type Inputs struct {
	Flags   Overrides
	Env     func(string) string
	WorkDir string
	User    *File
}

// Overrides are values that can come from a flag or an environment variable.
type Overrides struct {
	Profile  string
	AppURL   string
	Host     string
	ClientID string
	Domains  []string
	Output   string
	CACert   string
}

// Resolved is the effective configuration for one command.
type Resolved struct {
	ProfileName string
	Profile     Profile
	ProjectFile string
	Sources     map[string]Source
	// ProfileExists is false when the named profile is not in the user config.
	ProfileExists bool
}

// Resolve applies the precedence rules.
func Resolve(in Inputs) (*Resolved, error) {
	env := in.Env
	if env == nil {
		env = os.Getenv
	}
	user := in.User
	if user == nil {
		user = &File{}
	}
	var project *projectFile
	projectPath := ""
	if in.WorkDir != "" {
		if p := FindProjectFile(in.WorkDir); p != "" {
			pf, err := loadProject(p)
			if err != nil {
				return nil, err
			}
			project, projectPath = pf, p
		}
	}
	envOver := Overrides{
		Profile:  env("ICORE_PROFILE"),
		AppURL:   env("ICORE_APP_URL"),
		Host:     env("ICORE_HOST"),
		ClientID: env("ICORE_OAUTH_CLIENT_ID"),
		Output:   env("ICORE_OUTPUT"),
		CACert:   env("ICORE_CA_CERT"),
	}
	if d := env("ICORE_DOMAINS"); d != "" {
		envOver.Domains = SplitList(d)
	}

	r := &Resolved{Sources: map[string]Source{}, ProjectFile: projectPath}

	// Profile name.
	switch {
	case in.Flags.Profile != "":
		r.ProfileName, r.Sources["profile"] = in.Flags.Profile, SourceFlag
	case envOver.Profile != "":
		r.ProfileName, r.Sources["profile"] = envOver.Profile, SourceEnv
	case project != nil && project.Profile != "":
		r.ProfileName, r.Sources["profile"] = project.Profile, SourceProject
	case user.DefaultProfile != "":
		r.ProfileName, r.Sources["profile"] = user.DefaultProfile, SourceUser
	default:
		r.ProfileName, r.Sources["profile"] = DefaultProfile, SourceDefault
	}
	if err := ValidateProfileName(r.ProfileName); err != nil {
		return nil, err
	}
	base, ok := user.Profiles[r.ProfileName]
	r.ProfileExists = ok

	var proj Profile
	if project != nil {
		proj = project.settings()
	}
	pick := func(key string, flag, envv, projv, userv, def string) string {
		switch {
		case flag != "":
			r.Sources[key] = SourceFlag
			return flag
		case envv != "":
			r.Sources[key] = SourceEnv
			return envv
		case projv != "":
			r.Sources[key] = SourceProject
			return projv
		case userv != "":
			r.Sources[key] = SourceUser
			return userv
		case def != "":
			r.Sources[key] = SourceDefault
		}
		return def
	}
	r.Profile.AppURL = pick("app_url", in.Flags.AppURL, envOver.AppURL, proj.AppURL, base.AppURL, "")
	r.Profile.Host = pick("host", in.Flags.Host, envOver.Host, proj.Host, base.Host, "")
	r.Profile.ClientID = pick("client_id", in.Flags.ClientID, envOver.ClientID, proj.ClientID, base.ClientID, DefaultClientID)
	r.Profile.Output = pick("output", in.Flags.Output, envOver.Output, proj.Output, base.Output, "table")
	r.Profile.CACert = pick("ca_cert", in.Flags.CACert, envOver.CACert, proj.CACert, base.CACert, "")
	switch {
	case len(in.Flags.Domains) > 0:
		r.Profile.Domains, r.Sources["domains"] = in.Flags.Domains, SourceFlag
	case len(envOver.Domains) > 0:
		r.Profile.Domains, r.Sources["domains"] = envOver.Domains, SourceEnv
	case len(proj.Domains) > 0:
		r.Profile.Domains, r.Sources["domains"] = proj.Domains, SourceProject
	case len(base.Domains) > 0:
		r.Profile.Domains, r.Sources["domains"] = base.Domains, SourceUser
	}

	var err error
	if r.Profile.AppURL != "" {
		if r.Profile.AppURL, err = NormalizeURL(r.Profile.AppURL); err != nil {
			return nil, fmt.Errorf("app_url (from %s): %w", r.Sources["app_url"], err)
		}
	}
	if r.Profile.Host != "" {
		if r.Profile.Host, err = NormalizeURL(r.Profile.Host); err != nil {
			return nil, fmt.Errorf("host (from %s): %w", r.Sources["host"], err)
		}
	}
	if !contains(OutputFormats, r.Profile.Output) {
		return nil, fmt.Errorf("output (from %s): %q is not one of %s", r.Sources["output"], r.Profile.Output, strings.Join(OutputFormats, ", "))
	}
	for _, d := range r.Profile.Domains {
		if err := ValidateDomain(d); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// NormalizeURL requires https (http only for localhost) and strips paths and trailing slashes.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not a valid URL", raw)
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", fmt.Errorf("%q must use https", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("%q must be a bare origin like https://example.com", raw)
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// ValidateProfileName allows letters, digits, '-', '_' and '.'.
func ValidateProfileName(name string) error {
	if name == "" || len(name) > 64 {
		return fmt.Errorf("profile name must be 1-64 characters")
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return fmt.Errorf("profile name %q may only contain letters, digits, '-', '_' and '.'", name)
		}
	}
	return nil
}

// ValidateDomain mirrors iCORE's domain id rule: lowercase [a-z0-9_].
func ValidateDomain(d string) error {
	if d == "" || len(d) > 64 {
		return fmt.Errorf("domain %q must be 1-64 characters", d)
	}
	for _, c := range d {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return fmt.Errorf("domain %q may only contain lowercase letters, digits and '_'", d)
		}
	}
	return nil
}

// SplitList splits "a, b,c" into ["a","b","c"].
func SplitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ProfileNames lists the configured profiles in order.
func (f *File) ProfileNames() []string {
	names := make([]string, 0, len(f.Profiles))
	for n := range f.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
