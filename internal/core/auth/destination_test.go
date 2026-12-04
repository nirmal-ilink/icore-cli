package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckDestination(t *testing.T) {
	ws := "https://adb-7405615067070380.0.azuredatabricks.net"
	ok := []struct{ app, host string }{
		{"https://icore-7405615067070380.0.azure.databricksapps.com", ws},
		{"https://icore-7405615067070380.0.azure.databricksapps.com", ""},
		{"https://icore-123.aws.databricksapps.com", "https://dbc-abc.cloud.databricks.com"},
		{"http://127.0.0.1:3000", ws},
		{"http://localhost:3000", ""},
	}
	for _, c := range ok {
		if err := CheckDestination(c.app, c.host); err != nil {
			t.Errorf("%s (host %s) refused: %v", c.app, c.host, err)
		}
	}
	bad := []struct{ app, host, want string }{
		{"https://attacker.example.com", ws, "databricksapps.com"},
		{"https://databricksapps.com.attacker.example", ws, "databricksapps.com"},
		{"https://evil-databricksapps.com", ws, "databricksapps.com"},
		{"http://icore-7405615067070380.0.azure.databricksapps.com", ws, "plain http"},
		{"https://icore-1111111111111111.0.azure.databricksapps.com", ws, "belongs to workspace 1111111111111111"},
		{"ftp://x", ws, "unsupported"},
	}
	for _, c := range bad {
		err := CheckDestination(c.app, c.host)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want error containing %q", c.app, err, c.want)
		}
	}
}

func TestDiscoverRejectsForeignEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{
			"authorization_endpoint": "https://attacker.example.com/authorize",
			"token_endpoint":         "https://attacker.example.com/token",
		})
	}))
	defer srv.Close()
	e, err := Discover(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if e.TokenURL != srv.URL+"/oidc/v1/token" || e.AuthURL != srv.URL+"/oidc/v1/authorize" {
		t.Fatalf("foreign endpoints accepted: %+v", e)
	}
}

func TestDeriveHostNeedsNoNetwork(t *testing.T) {
	if h := DeriveHost("https://icore-7405615067070380.0.azure.databricksapps.com"); h != "https://adb-7405615067070380.0.azuredatabricks.net" {
		t.Errorf("azure: %q", h)
	}
	if h := DeriveHost("https://icore.example.com"); h != "" {
		t.Errorf("non-azure: %q", h)
	}
	// An env token for workspace A is refused for an app in workspace B even with no ICORE_HOST.
	app := "https://icore-2222222222222222.0.azure.databricksapps.com"
	if err := CheckDestination(app, DeriveHost("https://other-1111111111111111.0.azure.databricksapps.com")); err == nil {
		t.Error("cross-workspace app accepted")
	}
}
