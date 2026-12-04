package auth

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var azureWorkspaceRe = regexp.MustCompile(`(?i)^adb-(\d{6,})\.(\d+)\.azuredatabricks\.net$`)

// CheckWorkspaceHost accepts only Databricks workspace hosts over https (loopback
// http for tests). Sign-in codes, refresh tokens and service-principal secrets go there.
func CheckWorkspaceHost(host string) error {
	u, err := url.Parse(host)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid workspace host %q", host)
	}
	h := strings.ToLower(u.Hostname())
	if h == "127.0.0.1" || h == "localhost" || h == "::1" {
		return nil
	}
	if u.Scheme != "https" || !workspaceHostRe.MatchString(h) {
		return fmt.Errorf("refusing to use %s as the Databricks workspace: expected https://<workspace>.azuredatabricks.net, .cloud.databricks.com or .gcp.databricks.com", host)
	}
	return nil
}

// CheckDestination decides whether a Databricks token may be sent to appURL.
//
// A bearer token is accepted by every Databricks API the user can reach, so icore only
// sends it to a Databricks App (a host under databricksapps.com, which the Databricks
// Apps proxy terminates) and, for Azure, only to an app in the same workspace the token
// was issued for. Plain http is allowed for loopback addresses only, for local
// development of iCORE itself. Everything else is refused, whatever set the URL.
func CheckDestination(appURL, workspaceHost string) error {
	u, err := url.Parse(appURL)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid app URL %q", appURL)
	}
	h := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "http":
		if h == "localhost" || h == "127.0.0.1" || h == "::1" {
			return nil
		}
		return fmt.Errorf("refusing to send your token over plain http to %s", h)
	case "https":
	default:
		return fmt.Errorf("unsupported scheme in app URL %q", appURL)
	}
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return nil
	}
	if !strings.HasSuffix(h, ".databricksapps.com") {
		return fmt.Errorf("refusing to send your Databricks token to %s: iCORE runs as a Databricks App, whose address ends in .databricksapps.com", h)
	}
	if workspaceHost == "" {
		return nil
	}
	w, err := url.Parse(workspaceHost)
	if err != nil {
		return fmt.Errorf("invalid workspace host %q", workspaceHost)
	}
	app := azureAppRe.FindStringSubmatch(h)
	ws := azureWorkspaceRe.FindStringSubmatch(strings.ToLower(w.Hostname()))
	if app != nil && ws != nil && app[1] != ws[1] {
		return fmt.Errorf("refusing to send a token for workspace %s to %s: that app belongs to workspace %s", ws[1], h, app[1])
	}
	return nil
}
