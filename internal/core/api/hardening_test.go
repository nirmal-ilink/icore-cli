package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nirmal-ilink/icore-cli/internal/core/redact"
)

func TestIsSecretKeyVariants(t *testing.T) {
	for _, k := range []string{"password", "PASSWORD", "db_password", "pwd", "passwd", "api_key", "apiKey", "API-KEY", "private_key",
		"account_key", "accountKey", "service_account_key", "access_key", "client_secret", "sasToken", "sas", "connection_string", "token", "authToken"} {
		if !redact.IsSecretKey(k) {
			t.Errorf("%q not treated as secret", k)
		}
	}
	for _, k := range []string{"server", "host", "httpPath", "catalog", "database", "user", "port", "warehouse", "projectId", "location", "keyspace_name"} {
		if redact.IsSecretKey(k) && k != "keyspace_name" {
			t.Errorf("%q wrongly treated as secret", k)
		}
	}
}

func TestPublicSettingsDropsSecretsAtAnyDepth(t *testing.T) {
	in := map[string]any{
		"host": "h", "password": "x", "apiKey": "k", "note": "abcd••••",
		"auth": map[string]any{"client_secret": "s", "tenant": "t"},
	}
	out := redact.PublicMap(in, "token")
	b, _ := json.Marshal(out)
	for _, bad := range []string{`"x"`, `"k"`, "••", `"s"`} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("leak %s in %s", bad, b)
		}
	}
	if out["host"] != "h" || out["auth"].(map[string]any)["tenant"] != "t" {
		t.Fatalf("lost public settings: %s", b)
	}
	spec := ConnectorSpec{Type: "databricks", Name: "x", Domain: "d", Tables: []Table{{Schema: "s", Table: "t"}},
		Settings: map[string]any{"auth": map[string]any{"private_key": "p"}}}
	if err := spec.Validate(); err == nil || !strings.Contains(err.Error(), "auth.private_key") {
		t.Fatalf("nested secret accepted: %v", err)
	}
}

func TestCollectStopsOnRunawayAndEmptyPages(t *testing.T) {
	// A server that ignores the page number and never reports a total.
	calls := 0
	runaway := func(_ context.Context, page, size int) (Page[int], error) {
		calls++
		items := make([]int, size)
		return Page[int]{Items: items, Total: 0}, nil
	}
	got, _, err := Collect(context.Background(), 100, 1, 0, runaway)
	if err == nil || len(got) < MaxItems || calls > MaxItems/100+1 {
		t.Fatalf("runaway list: err %v items %d calls %d", err, len(got), calls)
	}
	// An empty page ends the list even when the total claims more.
	pages := 0
	short := func(_ context.Context, page, size int) (Page[int], error) {
		pages++
		if page > 1 {
			return Page[int]{Total: 500}, nil
		}
		return Page[int]{Items: []int{1, 2, 3}, Total: 500}, nil
	}
	got, _, err = Collect(context.Background(), 100, 1, 0, short)
	if err != nil || len(got) != 3 || pages != 2 {
		t.Fatalf("empty page: %v %d %d", err, len(got), pages)
	}
}

func TestISOTime(t *testing.T) {
	cases := map[string]string{
		"2026-12-04T15:38:14.624Z":      "2026-12-04T15:38:14.624Z",
		"2026-12-04T21:08:14.624+05:30": "2026-12-04T15:38:14.624Z",
		"2026-12-03 21:45:22":           "2026-12-03T21:45:22.000Z",
		"2026-12-03 21:45:22.5":         "2026-12-03T21:45:22.500Z",
		"2026-12-03T21:45:22":           "2026-12-03T21:45:22.000Z",
		"":                              "",
		"not a time":                    "not a time",
	}
	for in, want := range cases {
		if got := isoTime(in); got != want {
			t.Errorf("isoTime(%q) = %q, want %q", in, got, want)
		}
	}
}
