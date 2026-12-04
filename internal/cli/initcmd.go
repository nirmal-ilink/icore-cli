package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
)

type initResult struct {
	Profile  string   `json:"profile"`
	AppURL   string   `json:"app_url"`
	Host     string   `json:"host"`
	Default  bool     `json:"default_profile"`
	SignedIn bool     `json:"signed_in"`
	Email    string   `json:"email,omitempty"`
	Role     string   `json:"role,omitempty"`
	Domains  []string `json:"domains"`
	Config   string   `json:"config_file"`
}

func newInitCmd(app *App) *cobra.Command {
	var noLogin, noBrowser, makeDefault bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Set up icore: app URL, sign-in and defaults",
		Long: `Walk through first-time setup for a profile: the iCORE app URL, the
Databricks workspace it runs in, sign-in, and a default domain scope.

Every prompt has a flag, so setup can run with no prompts at all
(scripts, CI): pass --app-url and the other values, plus --yes to accept
defaults. Without a terminal, init never prompts.`,
		Example: `  icore init
  icore init --profile staging --app-url https://icore-123.0.azure.databricksapps.com
  icore init --app-url https://icore-123.0.azure.databricksapps.com --domain healthcare --no-login --yes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			interactive := app.IsInteractive() && !app.Yes
			_, f, path, err := app.Config()
			if err != nil {
				return err
			}

			// Profile.
			profile := app.G.Profile
			if profile == "" {
				def := f.DefaultProfile
				if def == "" {
					def = config.DefaultProfile
				}
				profile = def
				if interactive {
					if profile, err = app.ask("Profile name", def); err != nil {
						return err
					}
				}
			}
			if err := config.ValidateProfileName(profile); err != nil {
				return Usagef("%v", err)
			}
			existing := f.Profiles[profile]

			// App URL.
			appURL := app.G.AppURL
			if appURL == "" {
				appURL = existing.AppURL
				if interactive {
					if appURL, err = app.ask("iCORE app URL (e.g. https://icore-123.0.azure.databricksapps.com)", appURL); err != nil {
						return err
					}
				}
			}
			if appURL == "" {
				return Usagef("an app URL is required: pass --app-url")
			}
			if appURL, err = config.NormalizeURL(appURL); err != nil {
				return Usagef("app URL: %v", err)
			}

			// Workspace host.
			hc, err := app.HTTP()
			if err != nil {
				return err
			}
			host := app.G.Host
			if host == "" {
				host = existing.Host
				if host == "" || existing.AppURL != appURL {
					if h, derived, err := auth.DiscoverHost(ctx, hc, appURL); err == nil && (derived || interactive) {
						host = h // a redirect-found host is only offered at the prompt below, for confirmation
					}
				}
				if interactive {
					if host, err = app.ask("Databricks workspace URL", host); err != nil {
						return err
					}
				}
			}
			if host == "" {
				return Usagef("could not work out the Databricks workspace; pass --host https://<workspace>")
			}
			if host, err = config.NormalizeURL(host); err != nil {
				return Usagef("workspace URL: %v", err)
			}
			if err := auth.CheckWorkspaceHost(host); err != nil {
				return Usagef("%v", err)
			}

			// Save the profile before signing in, so login and refresh find it.
			if err := f.Set(profile, "app_url", appURL); err != nil {
				return Usagef("%v", err)
			}
			if err := f.Set(profile, "host", host); err != nil {
				return Usagef("%v", err)
			}
			if app.G.Output != "" {
				if err := f.Set(profile, "output", app.G.Output); err != nil {
					return Usagef("%v", err)
				}
			}
			isDefault := makeDefault || f.DefaultProfile == "" || f.DefaultProfile == profile
			if isDefault {
				f.DefaultProfile = profile
			}
			if err := f.Save(path); err != nil {
				return err
			}
			// Re-resolve with the saved profile.
			app.G.Profile = profile
			app.rt = rtState{}
			res := initResult{Profile: profile, AppURL: appURL, Host: host, Default: isDefault, Config: path, Domains: []string{}}

			// Sign in.
			login := !noLogin
			if login && !interactive {
				login = false // never start an interactive sign-in from a script
				if !app.machine() {
					fmt.Fprintf(app.Stderr, "Skipping sign-in (no terminal). Run: icore auth login%s\n", profileFlag(profile))
				}
			}
			if login && interactive {
				if s, err := app.Store(); err == nil {
					if _, err := s.Get(profile); err == nil {
						if ans, _ := app.ask("A credential is already stored for this profile. Sign in again? [y/N]", "n"); !isYes(ans) {
							login = false
						}
					}
				}
			}
			if login {
				lc := newAuthLoginCmd(app)
				lc.SetContext(ctx)
				if noBrowser {
					_ = lc.Flags().Set("no-browser", "true")
				}
				saved := app.Stdout
				app.Stdout = io.Discard // init prints its own summary
				err := lc.RunE(lc, nil)
				app.Stdout = saved
				if err != nil {
					return err
				}
			}

			// Confirm identity and choose a default domain scope.
			if a, _, err := app.API(ctx); err == nil {
				if me, _, err := a.Me(ctx); err == nil {
					res.SignedIn, res.Email, res.Role = true, me.Email, me.Role
					domains := app.G.Domains
					if len(domains) == 0 && interactive {
						if list, err := a.Domains(ctx); err == nil && len(list) > 0 {
							names := make([]string, len(list))
							for i, d := range list {
								names[i] = d.Domain
							}
							fmt.Fprintf(app.Stderr, "Domains in this iCORE: %s\n", strings.Join(names, ", "))
							ans, err := app.ask("Default domains, comma separated (blank = all)", joinComma(existing.Domains))
							if err != nil {
								return err
							}
							domains = config.SplitList(ans)
						}
					}
					if len(domains) > 0 || interactive {
						r, f2, p2, _ := app.Config()
						if err := f2.Set(r.ProfileName, "domains", strings.Join(domains, ",")); err != nil {
							return Usagef("%v", err)
						}
						if err := f2.Save(p2); err != nil {
							return err
						}
						res.Domains = append(res.Domains, domains...)
					}
				} else if !errors.Is(err, io.EOF) {
					fmt.Fprintf(app.Stderr, "warning: could not confirm the sign-in with iCORE: %s\n", asError(err).Error())
				}
			}
			if len(res.Domains) == 0 && len(app.G.Domains) > 0 {
				r, f2, p2, _ := app.Config()
				if err := f2.Set(r.ProfileName, "domains", strings.Join(app.G.Domains, ",")); err != nil {
					return Usagef("%v", err)
				}
				if err := f2.Save(p2); err != nil {
					return err
				}
				res.Domains = app.G.Domains
			}

			return app.print(res, func(w io.Writer) {
				fmt.Fprintf(w, "Profile %q saved to %s", res.Profile, res.Config)
				if res.Default {
					fmt.Fprint(w, " (default profile)")
				}
				fmt.Fprintln(w)
				fmt.Fprintf(w, "  app:       %s\n  workspace: %s\n", res.AppURL, res.Host)
				if res.SignedIn {
					fmt.Fprintf(w, "  signed in: %s (%s)\n", res.Email, res.Role)
				}
				scope := "all domains"
				if len(res.Domains) > 0 {
					scope = strings.Join(res.Domains, ", ")
				}
				fmt.Fprintf(w, "  domains:   %s\n", scope)
				fmt.Fprintln(app.Stderr, "\nNext: icore doctor")
			})
		},
	}
	cmd.Flags().BoolVar(&noLogin, "no-login", false, "save the profile without signing in")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "sign in by pasting a URL instead of opening a browser")
	cmd.Flags().BoolVar(&makeDefault, "default", false, "make this the default profile")
	return cmd
}

// ask prompts on stderr and reads one line; empty input keeps def.
func (app *App) ask(label, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(app.Stderr, "%s [%s]: ", label, def)
	} else {
		fmt.Fprintf(app.Stderr, "%s: ", label)
	}
	line, err := readLine(app.Stdin)
	if err != nil && line == "" {
		if errors.Is(err, io.EOF) {
			return def, nil
		}
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	return line, nil
}

func isYes(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "y" || s == "yes"
}

// readLine reads up to a newline one byte at a time, so nothing is buffered away
// from later readers of the same stream.
func readLine(r io.Reader) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n == 1 {
			if sb.Len() >= 4096 {
				return "", errors.New("input line longer than 4096 characters")
			}
			if buf[0] == '\n' {
				return strings.TrimRight(sb.String(), "\r"), nil
			}
			sb.WriteByte(buf[0])
		}
		if err != nil {
			return strings.TrimRight(sb.String(), "\r"), err
		}
	}
}
