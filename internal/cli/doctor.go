package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/client"
	"github.com/nirmal-ilink/icore-cli/internal/release"
)

type check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail, skip
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

type doctorReport struct {
	Profile string  `json:"profile"`
	OK      bool    `json:"ok"`
	Checks  []check `json:"checks"`
}

func newDoctorCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check that icore can reach and use iCORE",
		Long: `Run checks on configuration, network and TLS, clock, credential, the iCORE
API and the icore version, and print a fix for each problem. Exits 0 when no
check fails (warnings allowed), 1 otherwise.`,
		Example: `  icore doctor
  icore doctor --profile staging --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rep := app.runDoctor(cmd.Context())
			if err := app.print(rep, func(w io.Writer) {
				rows := [][]string{}
				for _, c := range rep.Checks {
					rows = append(rows, []string{strings.ToUpper(c.Status), c.Name, c.Detail})
					if c.Fix != "" {
						rows = append(rows, []string{"", "", "fix: " + c.Fix})
					}
				}
				app.table(w, []string{"STATUS", "CHECK", "DETAIL"}, rows)
			}); err != nil {
				return err
			}
			if !rep.OK {
				return &Error{Code: ExitError, Message: "doctor found problems", Hint: "see the fixes above"}
			}
			return nil
		},
	}
}

func (app *App) runDoctor(ctx context.Context) doctorReport {
	rep := doctorReport{OK: true}
	add := func(c check) {
		if c.Status == "fail" {
			rep.OK = false
		}
		rep.Checks = append(rep.Checks, c)
	}

	// 1. icore version (no release check when the user turned outside calls off).
	var latest string
	var verr error
	offline := release.TelemetryOff() || !updateCheckEnabled()
	if !offline {
		vctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		latest, verr = release.NewClient(stateDirOrEmpty(), app.releaseHTTP()).Latest(vctx)
		cancel()
	}
	switch {
	case offline:
		add(check{"icore version", "ok", buildinfo.Version + " (release check off)", ""})
	case verr != nil:
		add(check{"icore version", "warn", fmt.Sprintf("%s; could not check for updates: %v", buildinfo.Version, verr), ""})
	case release.Newer(latest, buildinfo.Version):
		add(check{"icore version", "warn", fmt.Sprintf("%s; %s is available", buildinfo.Version, latest), "icore upgrade"})
	default:
		add(check{"icore version", "ok", buildinfo.Version + " (latest)", ""})
	}

	// 2. Configuration.
	r, _, path, err := app.Config()
	if err != nil {
		add(check{"configuration", "fail", asError(err).Error(), "fix the setting, or run: icore init"})
		return rep
	}
	rep.Profile = r.ProfileName
	if r.Profile.AppURL == "" {
		add(check{"configuration", "fail", fmt.Sprintf("profile %q has no app URL (%s)", r.ProfileName, path), "icore init"})
		return rep
	}
	src := ""
	if r.ProjectFile != "" {
		src = ", project file " + r.ProjectFile
	}
	add(check{"configuration", "ok", fmt.Sprintf("profile %q, app %s%s", r.ProfileName, r.Profile.AppURL, src), ""})

	hc, err := app.HTTP()
	if err != nil {
		add(check{"network", "fail", asError(err).Error(), "check --ca-cert / ICORE_CA_CERT"})
		return rep
	}

	// 3. Workspace reachability, TLS and clock.
	host := r.Profile.Host
	if host == "" {
		if h, _, err := auth.DiscoverHost(ctx, hc, r.Profile.AppURL); err == nil {
			host = h
		}
	}
	if host == "" {
		add(check{"workspace", "fail", "workspace host unknown", "icore config set host https://<workspace>"})
	} else {
		date, err := probe(ctx, hc, host+"/oidc/.well-known/oauth-authorization-server")
		if err != nil {
			ce := networkFix(err)
			add(check{"workspace", "fail", fmt.Sprintf("cannot reach %s: %s", host, ce.msg), ce.fix})
		} else {
			add(check{"workspace", "ok", host + " reachable over TLS", ""})
			if !date.IsZero() {
				skew := time.Since(date)
				abs := skew
				if abs < 0 {
					abs = -abs
				}
				switch {
				case abs > 5*time.Minute:
					add(check{"clock", "fail", fmt.Sprintf("this clock is off by %s from the server", skew.Round(time.Second)), "sync the system clock (tokens are rejected outside a few minutes)"})
				case abs > time.Minute:
					add(check{"clock", "warn", fmt.Sprintf("off by %s from the server", skew.Round(time.Second)), "sync the system clock"})
				default:
					add(check{"clock", "ok", fmt.Sprintf("within %s of the server", abs.Round(time.Second)), ""})
				}
			}
		}
	}

	// 4. Credential.
	a, s, err := app.API(ctx)
	if err != nil {
		add(check{"credential", "fail", asError(err).Error(), asError(err).Hint})
		return rep
	}
	detail := string(s.Method)
	if s.Method == auth.MethodStored {
		if st, err := app.Store(); err == nil {
			detail += " in the " + st.Name()
			if st.Name() == "file" {
				add(check{"credential storage", "warn", "OS keychain unavailable; using a file readable only by you", "install or unlock the OS keychain"})
			}
		}
	}
	if exp := s.Expiry(); !exp.IsZero() {
		if time.Until(exp) < 0 && !s.Refreshable() {
			add(check{"credential", "fail", detail + ", expired " + exp.Local().Format(time.RFC822), "icore auth login" + profileFlag(r.ProfileName)})
			return rep
		}
		detail += ", expires " + exp.Local().Format(time.RFC822)
		if s.Refreshable() {
			detail += " (renews automatically)"
		}
	}
	add(check{"credential", "ok", detail, ""})

	// 5. iCORE API.
	me, err := meOrNil(ctx, a)
	if err != nil {
		e := asError(err)
		fix := e.Hint
		var ce *client.Error
		if errors.As(err, &ce) && ce.Kind == client.KindNotFound {
			fix = "this iCORE deployment predates GET /api/me; ask an admin to upgrade iCORE"
		}
		msg := e.Error()
		if e.RequestID != "" {
			msg += " (request id " + e.RequestID + ")"
		}
		add(check{"iCORE API", "fail", msg, fix})
		return rep
	}
	add(check{"iCORE API", "ok", fmt.Sprintf("signed in as %s, role %s, iCORE %s", me.Email, me.Role, me.AppVersion), ""})
	if me.APIVersion != api.SupportedMeVersion {
		add(check{"API compatibility", "warn", fmt.Sprintf("server API version %d, this icore expects %d", me.APIVersion, api.SupportedMeVersion), "icore upgrade"})
	} else {
		add(check{"API compatibility", "ok", fmt.Sprintf("API version %d", me.APIVersion), ""})
	}
	return rep
}

// probe GETs a URL without credentials and returns the server's Date header.
func probe(ctx context.Context, hc *http.Client, url string) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return time.Time{}, err
	}
	res, err := hc.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	_ = res.Body.Close()
	return parseHTTPDate(res.Header.Get("Date")), nil
}

// parseHTTPDate accepts RFC 1123 dates, including the single-digit day some
// servers send ("Fri, 4 Dec 2026 14:09:54 GMT"), which http.ParseTime rejects.
func parseHTTPDate(v string) time.Time {
	if t, err := http.ParseTime(v); err == nil {
		return t
	}
	for _, layout := range []string{"Mon, 2 Jan 2006 15:04:05 MST", "2 Jan 2006 15:04:05 MST"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

type fixMsg struct{ msg, fix string }

func networkFix(err error) fixMsg {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "certificate"):
		return fixMsg{msg, "behind a TLS-inspecting proxy? pass --ca-cert <pem> or set ICORE_CA_CERT"}
	case strings.Contains(msg, "no such host"):
		return fixMsg{msg, "check the URL and DNS; behind a proxy? set HTTPS_PROXY"}
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
		return fixMsg{msg, "check your network or HTTPS_PROXY"}
	}
	return fixMsg{msg, "check your network or HTTPS_PROXY"}
}
