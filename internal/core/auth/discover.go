package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var workspaceHostRe = regexp.MustCompile(`(?i)^[a-z0-9.-]+\.(azuredatabricks\.net|cloud\.databricks\.com|gcp\.databricks\.com|databricks\.azure\.us|databricks\.azure\.cn)$`)

// azureAppRe matches <name>-<workspace id>.<shard>.azure.databricksapps.com.
var azureAppRe = regexp.MustCompile(`(?i)^[a-z0-9-]+-(\d{6,})\.(\d+)\.azure\.databricksapps\.com$`)

// DiscoverHost finds the Databricks workspace behind an iCORE app URL. An Azure app
// URL carries the workspace id, so the host is derived from it with no network call
// (derived=true). Otherwise it asks the app without credentials and reads the sign-in
// redirect (derived=false): callers must have the user confirm such a host, because a
// redirect could name any Databricks tenant.
func DiscoverHost(ctx context.Context, hc *http.Client, appURL string) (host string, derived bool, err error) {
	u, err := url.Parse(appURL)
	if err != nil {
		return "", false, err
	}
	if m := azureAppRe.FindStringSubmatch(u.Hostname()); m != nil {
		return fmt.Sprintf("https://adb-%s.%s.azuredatabricks.net", m[1], m[2]), true, nil
	}
	c := *hc
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, appURL+"/api/me", nil)
	if err == nil {
		if res, err := c.Do(req); err == nil {
			_ = res.Body.Close()
			if loc := res.Header.Get("Location"); loc != "" {
				if lu, err := url.Parse(loc); err == nil && lu.Scheme == "https" && workspaceHostRe.MatchString(lu.Hostname()) {
					return "https://" + strings.ToLower(lu.Host), false, nil
				}
			}
		}
	}
	return "", false, fmt.Errorf("could not work out the Databricks workspace for %s; pass --host https://<workspace>", appURL)
}

// DeriveHost returns the workspace host an Azure app URL names, or "" (no network).
func DeriveHost(appURL string) string {
	u, err := url.Parse(appURL)
	if err != nil {
		return ""
	}
	if m := azureAppRe.FindStringSubmatch(u.Hostname()); m != nil {
		return fmt.Sprintf("https://adb-%s.%s.azuredatabricks.net", m[1], m[2])
	}
	return ""
}
