package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
)

func newAuthCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Sign in to iCORE and manage credentials",
		Long: `Sign in to the Databricks workspace that hosts your iCORE app.

iCORE identifies you through Databricks, so icore signs you in there (OAuth with
PKCE, no secret) and keeps the token in your OS keychain. CI pipelines use a
service principal instead: set ICORE_CLIENT_ID and ICORE_CLIENT_SECRET.`,
		Example: `  icore auth login
  icore auth login --no-browser
  echo "$TOKEN" | icore auth login --with-token
  icore auth status --json`,
	}
	cmd.AddCommand(newAuthLoginCmd(app), newAuthStatusCmd(app), newAuthLogoutCmd(app), newAuthTokenCmd(app))
	return cmd
}

// ensureHost returns the workspace host for the profile, discovering and saving it if needed.
func (a *App) ensureHost(ctx context.Context) (string, error) {
	r, f, path, err := a.Config()
	if err != nil {
		return "", err
	}
	if r.Profile.Host != "" {
		return r.Profile.Host, nil
	}
	if r.Profile.AppURL == "" {
		return "", &Error{Code: ExitUsage, Message: fmt.Sprintf("profile %q has no app URL or workspace host", r.ProfileName), Hint: "run: icore init"}
	}
	hc, err := a.HTTP()
	if err != nil {
		return "", err
	}
	host, derived, err := auth.DiscoverHost(ctx, hc, r.Profile.AppURL)
	if err != nil {
		return "", &Error{Code: ExitUsage, Message: err.Error()}
	}
	if !derived {
		if !a.IsInteractive() {
			return "", &Error{Code: ExitUsage, Message: fmt.Sprintf("the app redirects to the workspace %s, which icore cannot confirm on its own", host),
				Hint: "if that is your workspace, pass --host " + host}
		}
		ans, err := a.ask(fmt.Sprintf("The app sends sign-in to %s. Is that your Databricks workspace? [y/N]", host), "n")
		if err != nil || !isYes(ans) {
			return "", &Error{Code: ExitUsage, Message: "workspace not confirmed", Hint: "pass --host https://<your workspace>"}
		}
	}
	if r.ProfileExists {
		if err := f.Set(r.ProfileName, "host", host); err == nil {
			_ = f.Save(path)
		}
	}
	r.Profile.Host = host
	return host, nil
}

func newAuthLoginCmd(app *App) *cobra.Command {
	var noBrowser, withToken bool
	var clientID string
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Sign in with your browser (or a token)",
		Long: `Sign in to the Databricks workspace behind your iCORE app and store the
credential in the OS keychain for the selected profile.

By default this opens your browser. On a machine without one (SSH, containers)
use --no-browser: open the printed link anywhere, sign in, and paste back the
address your browser ends on. --with-token reads an existing Databricks OAuth
access token from stdin; it is not refreshed, so it stops working when it expires.`,
		Example: `  icore auth login
  icore auth login --profile staging
  icore auth login --no-browser
  databricks auth token --host https://adb-123.0.azuredatabricks.net | jq -r .access_token | icore auth login --with-token`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			r, _, _, err := app.Config()
			if err != nil {
				return err
			}
			host, err := app.ensureHost(ctx)
			if err != nil {
				return err
			}
			if clientID == "" {
				clientID = r.Profile.ClientID
			}
			store, err := app.Store()
			if err != nil {
				return err
			}
			hc, err := app.HTTP()
			if err != nil {
				return err
			}

			var cred *auth.Credential
			if withToken {
				tok, err := readSecret(app, "Paste the access token: ")
				if err != nil {
					return err
				}
				if strings.HasPrefix(tok, "dapi") {
					return &Error{Code: ExitUsage, Message: "that is a Databricks personal access token; Databricks Apps (and so iCORE) accept only OAuth tokens",
						Hint: "run icore auth login, or pass an OAuth token (e.g. from: databricks auth token --host <workspace>)"}
				}
				if parts := strings.Split(tok, "."); len(parts) != 3 || !strings.HasPrefix(tok, "eyJ") || parts[1] == "" {
					return &Error{Code: ExitUsage, Message: "that is not a Databricks OAuth access token (a JWT: three dot-separated parts starting with eyJ)",
						Hint: "get one with: databricks auth token --host <workspace>, or run icore auth login"}
				}
				cred = &auth.Credential{Kind: auth.KindToken, AccessToken: tok, Expiry: auth.JWTExpiry(tok), Host: host}
			} else {
				if noBrowser && !app.IsInteractive() {
					return Usagef("--no-browser needs an interactive terminal to paste the final URL into")
				}
				cred, err = auth.Login(ctx, auth.LoginOptions{
					Host: host, ClientID: clientID, HTTP: hc,
					NoBrowser: noBrowser, OpenBrowser: openBrowser,
					In: app.Stdin, Out: app.Stderr,
				})
				if err != nil {
					return &Error{Code: ExitAuth, Message: err.Error()}
				}
			}
			cred.AppURL = r.Profile.AppURL
			prev, _ := store.Get(r.ProfileName)
			if err := store.Set(r.ProfileName, cred); err != nil {
				return fmt.Errorf("saving the credential: %w", err)
			}
			// A token iCORE refuses is not kept: put back what was there before.
			undo := func() {
				if prev != nil {
					_ = store.Set(r.ProfileName, prev)
				} else {
					_ = store.Delete(r.ProfileName)
				}
			}
			if err := app.rememberProfile(host, clientID); err != nil {
				return err
			}

			res := loginResult{Profile: r.ProfileName, Host: host, Storage: store.Name(), Kind: string(cred.Kind)}
			if !cred.Expiry.IsZero() {
				res.Expires = cred.Expiry.UTC().Format("2006-01-02T15:04:05.000Z")
			}
			if r.Profile.AppURL != "" {
				a, _, err := app.API(ctx)
				if err == nil {
					me, _, err := a.Me(ctx)
					switch {
					case err != nil && withToken && asError(err).Code == ExitAuth:
						undo()
						e := asError(err)
						e.Message = "iCORE did not accept this token, so it was not stored: " + e.Message
						return e
					case err != nil:
						res.Warning = "signed in to the workspace, but iCORE did not confirm it: " + asError(err).Error()
					default:
						res.Email, res.Role = me.Email, me.Role
					}
				}
			}
			return app.print(res, func(w io.Writer) {
				if res.Email != "" {
					fmt.Fprintf(w, "Signed in to iCORE as %s (%s), profile %q.\n", res.Email, res.Role, res.Profile)
				} else {
					fmt.Fprintf(w, "Signed in to %s, profile %q.\n", res.Host, res.Profile)
				}
				if res.Warning != "" {
					fmt.Fprintf(app.Stderr, "warning: %s\n", res.Warning)
				}
				fmt.Fprintf(app.Stderr, "Credential stored in the %s.\nNext: icore doctor\n", res.Storage)
			})
		},
	}
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "print the sign-in URL instead of opening a browser")
	cmd.Flags().BoolVar(&withToken, "with-token", false, "read an access token from stdin instead of signing in")
	cmd.Flags().StringVar(&clientID, "client-id", "", "OAuth client id (default: the profile's client_id, else databricks-cli)")
	cmd.MarkFlagsMutuallyExclusive("no-browser", "with-token")
	return cmd
}

type loginResult struct {
	Profile string `json:"profile"`
	Host    string `json:"host"`
	Email   string `json:"email,omitempty"`
	Role    string `json:"role,omitempty"`
	Kind    string `json:"credential"`
	Storage string `json:"storage"`
	Expires string `json:"expires_at,omitempty"`
	Warning string `json:"warning,omitempty"`
}

// rememberProfile records host and client id in the profile so later refreshes work.
func (a *App) rememberProfile(host, clientID string) error {
	r, f, path, err := a.Config()
	if err != nil {
		return err
	}
	changed := false
	if cur, _ := f.Get(r.ProfileName, "host"); cur == "" {
		if err := f.Set(r.ProfileName, "host", host); err != nil {
			return err
		}
		changed = true
	}
	if r.Profile.AppURL != "" {
		if cur, _ := f.Get(r.ProfileName, "app_url"); cur == "" {
			_ = f.Set(r.ProfileName, "app_url", r.Profile.AppURL)
			changed = true
		}
	}
	if clientID != "" && clientID != config.DefaultClientID {
		if cur, _ := f.Get(r.ProfileName, "client_id"); cur != clientID {
			_ = f.Set(r.ProfileName, "client_id", clientID)
			changed = true
		}
	}
	if changed {
		return f.Save(path)
	}
	return nil
}

func readSecret(app *App, prompt string) (string, error) {
	return readSecretValue(app, prompt, false)
}

// readSecretValue reads a secret without echo (terminal) or from stdin. multiline
// allows JSON keys (BigQuery service accounts) that span lines.
func readSecretValue(app *App, prompt string, multiline bool) (string, error) {
	var raw []byte
	var err error
	if f, ok := app.Stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(app.Stderr, prompt)
		raw, err = term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(app.Stderr)
	} else {
		raw, err = io.ReadAll(io.LimitReader(app.Stdin, 64<<10))
	}
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return "", Usagef("no token on stdin")
	}
	if !multiline && strings.ContainsAny(tok, " \t\r\n") {
		return "", Usagef("the secret must be a single line")
	}
	return tok, nil
}

// openBrowser opens url with the OS handler. The URL is passed as an argument, never through a shell.
func openBrowser(url string) error {
	if !strings.HasPrefix(url, "https://") {
		return errors.New("refusing to open a non-https URL")
	}
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", url) // #nosec G204 -- https URL on the workspace host, passed as an argument (no shell)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url) // #nosec G204 -- https URL on the workspace host, no shell
	default:
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("no graphical display")
		}
		c = exec.Command("xdg-open", url) // #nosec G204 -- https URL on the workspace host, no shell
	}
	return c.Start()
}

type statusResult struct {
	Profile     string `json:"profile"`
	AppURL      string `json:"app_url"`
	Host        string `json:"host"`
	SignedIn    bool   `json:"signed_in"`
	Method      string `json:"method,omitempty"`
	Storage     string `json:"storage,omitempty"`
	Expires     string `json:"expires_at,omitempty"`
	Refreshable bool   `json:"refreshable"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Role        string `json:"role,omitempty"`
	AppVersion  string `json:"app_version,omitempty"`
	RequestID   string `json:"request_id,omitempty"`
}

func newAuthStatusCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show who you are signed in as",
		Long: `Show the selected profile, how it authenticates, and the identity and role
iCORE sees for it (from GET /api/me). Exits 3 when not signed in or when the
credential is rejected.`,
		Example: `  icore auth status
  icore auth status --profile staging --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			r, _, _, err := app.Config()
			if err != nil {
				return err
			}
			res := statusResult{Profile: r.ProfileName, AppURL: r.Profile.AppURL, Host: r.Profile.Host}
			a, src, err := app.API(ctx)
			if err != nil {
				return err
			}
			res.SignedIn = true
			res.Method = string(src.Method)
			res.Refreshable = src.Refreshable()
			if res.Host == "" {
				res.Host = src.Host
			}
			if src.Method == auth.MethodStored {
				if s, err := app.Store(); err == nil {
					res.Storage = s.Name()
				}
			}
			me, _, err := a.Me(ctx)
			if err != nil {
				return err
			}
			if exp := src.Expiry(); !exp.IsZero() {
				res.Expires = exp.UTC().Format("2006-01-02T15:04:05.000Z")
			}
			res.Email, res.DisplayName, res.Role, res.AppVersion, res.RequestID = auth.Printable(me.Email), auth.Printable(me.DisplayName), auth.Printable(me.Role), auth.Printable(me.AppVersion), auth.Printable(me.RequestID)
			return app.print(res, func(w io.Writer) {
				how := res.Method
				if res.Storage != "" {
					how += ", " + res.Storage
				}
				rows := [][]string{
					{"signed in as", res.Email + " (" + res.DisplayName + ")"},
					{"role", res.Role},
					{"profile", res.Profile},
					{"app", res.AppURL + " (iCORE " + res.AppVersion + ")"},
					{"workspace", res.Host},
					{"credential", how},
				}
				if res.Expires != "" {
					note := ""
					if res.Refreshable {
						note = " (renews automatically)"
					}
					rows = append(rows, []string{"token expires", res.Expires + note})
				}
				app.table(w, []string{"FIELD", "VALUE"}, rows)
			})
		},
	}
}

func newAuthLogoutCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove the stored credential for a profile",
		Long: `Delete the profile's stored credential from this machine. The token itself
stays valid at Databricks until it expires (about an hour); refresh tokens can
be revoked by a workspace admin.`,
		Example: `  icore auth logout
  icore auth logout --profile staging`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, _, _, err := app.Config()
			if err != nil {
				return err
			}
			store, err := app.Store()
			if err != nil {
				return err
			}
			_, getErr := store.Get(r.ProfileName)
			if err := store.Delete(r.ProfileName); err != nil {
				return err
			}
			res := logoutResult{Profile: r.ProfileName, Removed: getErr == nil}
			return app.print(res, func(w io.Writer) {
				if getErr == nil {
					fmt.Fprintf(w, "Signed out of profile %q.\n", r.ProfileName)
				} else {
					fmt.Fprintf(w, "Profile %q had no stored credential.\n", r.ProfileName)
				}
			})
		},
	}
}

func newAuthTokenCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "Print a current access token",
		Long: `Print an access token for the profile, renewing it first if it is about to
expire. Useful for calling the iCORE API with other tools. Treat the output as a
secret.`,
		Example: `  icore auth token
  curl -H "Authorization: Bearer $(icore auth token)" "$(icore config get app_url)/api/me"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, src, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			tok, err := src.Token(cmd.Context())
			if err != nil {
				return &Error{Code: ExitAuth, Message: err.Error()}
			}
			if app.machine() {
				res := tokenResult{AccessToken: tok}
				if exp := src.Expiry(); !exp.IsZero() {
					res.ExpiresAt = exp.UTC().Format("2006-01-02T15:04:05.000Z")
				}
				return app.print(res, nil)
			}
			fmt.Fprintln(app.Stdout, tok)
			return nil
		},
	}
}

// meOrNil is used by doctor: returns /api/me or the error.
func meOrNil(ctx context.Context, a *api.API) (*api.Me, error) {
	me, _, err := a.Me(ctx)
	return me, err
}
