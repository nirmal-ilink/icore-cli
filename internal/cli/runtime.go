package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/client"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
)

// Globals are the global flags.
type Globals struct {
	Profile string
	AppURL  string
	Host    string
	Output  string
	CACert  string
	Domains []string
	Debug   bool
	Verbose bool
}

// rtState lazily builds what commands need, once per invocation.
type rtState struct {
	cfgFile  *config.File
	cfgPath  string
	resolved *config.Resolved
	store    auth.Store
	hc       *http.Client
}

// Config resolves the effective configuration.
func (a *App) Config() (*config.Resolved, *config.File, string, error) {
	if a.rt.resolved != nil {
		return a.rt.resolved, a.rt.cfgFile, a.rt.cfgPath, nil
	}
	f, p, err := config.Load()
	if err != nil {
		return nil, nil, "", &Error{Code: ExitUsage, Message: err.Error(), Hint: "fix or delete the file, then run icore init"}
	}
	wd, _ := os.Getwd()
	if a.noProjectConfig {
		wd = "" // a project's .icore.toml must not steer a long-running server
	}
	r, err := config.Resolve(config.Inputs{
		Flags: config.Overrides{
			Profile: a.G.Profile, AppURL: a.G.AppURL, Host: a.G.Host,
			Output: a.G.Output, CACert: a.G.CACert, Domains: a.G.Domains,
		},
		WorkDir: wd,
		User:    f,
	})
	if err != nil {
		return nil, nil, "", &Error{Code: ExitUsage, Message: err.Error()}
	}
	a.rt.cfgFile, a.rt.cfgPath, a.rt.resolved = f, p, r
	return r, f, p, nil
}

// HTTP returns the shared HTTP client (TLS and proxy settings applied).
func (a *App) HTTP() (*http.Client, error) {
	if a.rt.hc != nil {
		return a.rt.hc, nil
	}
	r, _, _, err := a.Config()
	if err != nil {
		return nil, err
	}
	hc, err := client.NewHTTP(r.Profile.CACert, 5*time.Minute)
	if err != nil {
		return nil, &Error{Code: ExitUsage, Message: err.Error()}
	}
	a.rt.hc = hc
	return hc, nil
}

// Store opens the credential store (keychain, else file with a warning).
func (a *App) Store() (auth.Store, error) {
	if a.rt.store != nil {
		return a.rt.store, nil
	}
	s, err := auth.OpenStore(func(msg string) { fmt.Fprintln(a.Stderr, msg) })
	if err != nil {
		return nil, err
	}
	a.rt.store = s
	return s, nil
}

// API returns an authenticated iCORE API for the resolved profile.
func (a *App) API(ctx context.Context) (*api.API, *auth.Source, error) {
	r, _, _, err := a.Config()
	if err != nil {
		return nil, nil, err
	}
	if r.Profile.AppURL == "" {
		return nil, nil, &Error{Code: ExitUsage, Message: fmt.Sprintf("profile %q has no app URL", r.ProfileName), Hint: "run: icore init"}
	}
	hc, err := a.HTTP()
	if err != nil {
		return nil, nil, err
	}
	env := auth.EnvFromOS()
	var store auth.Store
	if env.Token == "" && env.ClientID == "" && env.ClientSecret == "" {
		if store, err = a.Store(); err != nil {
			return nil, nil, err
		}
	}
	src, err := auth.Resolve(r.ProfileName, r.Profile.Host, env, store, hc)
	if errors.Is(err, auth.ErrNotSignedIn) {
		return nil, nil, &Error{Code: ExitAuth, Message: fmt.Sprintf("not signed in (profile %q)", r.ProfileName), Hint: "run: icore auth login" + profileFlag(r.ProfileName)}
	}
	if err != nil {
		return nil, nil, &Error{Code: ExitAuth, Message: err.Error()}
	}
	host := src.Host
	if host == "" {
		// An environment token with no ICORE_HOST: an Azure app URL names its workspace,
		// so the same-workspace check still applies.
		host = auth.DeriveHost(r.Profile.AppURL)
	}
	if r.Sources["profile"] == config.SourceProject && !a.noProjectConfig && !a.projectNoted {
		a.projectNoted = true
		fmt.Fprintf(a.Stderr, "Using profile %q from %s\n", r.ProfileName, r.ProjectFile)
	}
	if err := auth.CheckDestination(r.Profile.AppURL, host); err != nil {
		return nil, nil, &Error{Code: ExitUsage, Message: err.Error(), Hint: "check the app URL: icore config get app_url"}
	}
	if bound := src.BoundApp(); bound != "" && !strings.EqualFold(bound, r.Profile.AppURL) {
		return nil, nil, &Error{Code: ExitAuth,
			Message: fmt.Sprintf("the sign-in stored for profile %q was made for %s, not %s", r.ProfileName, bound, r.Profile.AppURL),
			Hint:    "sign in for this app with: icore auth login" + profileFlag(r.ProfileName)}
	}
	if err := src.BindApp(r.Profile.AppURL); err != nil {
		return nil, nil, fmt.Errorf("saving the credential binding: %w", err)
	}
	c := client.New(r.Profile.AppURL, src, hc)
	if a.G.Debug || a.Verbose {
		c.Debug = a.Stderr
		c.DebugBodies = a.G.Debug
		c.DebugFullBodies = a.G.Debug && strings.EqualFold(os.Getenv("ICORE_DEBUG_BODIES"), "full")
		if c.DebugFullBodies {
			fmt.Fprintln(a.Stderr, "Note: ICORE_DEBUG_BODIES=full logs whole bodies, including record data; secrets and email addresses are still removed.")
		}
	}
	return &api.API{C: c}, src, nil
}

func profileFlag(name string) string {
	if name == config.DefaultProfile {
		return ""
	}
	return " --profile " + name
}

// fromClientError maps a client.Error to the CLI error and exit code.
func fromClientError(e *client.Error) *Error {
	out := &Error{Message: e.Message, Hint: e.Hint, RequestID: e.RequestID, Retryable: e.Retryable(), Err: e}
	switch e.Kind {
	case client.KindAuth, client.KindForbidden:
		out.Code = ExitAuth
	case client.KindNotFound:
		out.Code = ExitNotFound
	case client.KindConflict:
		out.Code = ExitConflict
	case client.KindValidation:
		out.Code = ExitUsage
	case client.KindRetryable, client.KindUnavailable:
		out.Code = ExitRetryable
	case client.KindNetwork:
		out.Code = ExitNetwork
	default:
		out.Code = ExitError
	}
	return out
}

// stateDirOrEmpty returns the state directory, or "" if it cannot be determined.
func stateDirOrEmpty() string {
	d, err := paths.StateDir()
	if err != nil {
		return ""
	}
	return d
}

// releaseHTTP is the client for GitHub Releases and the Sigstore trust root: the
// same TLS, CA and proxy settings as API calls, with a longer timeout for downloads.
// nil (a default client) if the configuration cannot be read.
func (a *App) releaseHTTP() *http.Client {
	r, _, _, err := a.Config()
	if err != nil {
		return nil
	}
	hc, err := client.NewHTTP(r.Profile.CACert, 10*time.Minute)
	if err != nil {
		return nil
	}
	return hc
}

// notifierHTTP serves the background release check, which starts before flags are
// parsed: it uses ICORE_CA_CERT or the default profile's ca_cert.
func notifierHTTP() *http.Client {
	ca := os.Getenv("ICORE_CA_CERT")
	if ca == "" {
		if f, _, err := config.Load(); err == nil {
			if r, err := config.Resolve(config.Inputs{User: f}); err == nil {
				ca = r.Profile.CACert
			}
		}
	}
	hc, err := client.NewHTTP(ca, 10*time.Second)
	if err != nil {
		return nil
	}
	return hc
}
