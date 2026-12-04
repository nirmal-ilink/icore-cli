package redact

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestJSONScrubsSecretsAtAnyDepth(t *testing.T) {
	in := `{"formValues":{"password":"hunter2","host":"h","nested":[{"api_key":"k1"}]},"token":"t","note":"abcd••••","ok":1}`
	out := JSON([]byte(in))
	for _, leak := range []string{"hunter2", "k1", `"t"`, "••"} {
		if strings.Contains(out, leak) {
			t.Fatalf("leak %q in %s", leak, out)
		}
	}
	if !strings.Contains(out, `"host":"h"`) || !strings.Contains(out, `"ok":1`) {
		t.Fatalf("lost data: %s", out)
	}
}

func TestTextScrubsTokens(t *testing.T) {
	jwt := fakeJWT()
	for _, in := range []string{
		"Bearer " + jwt,
		"token=" + jwt,
		"pat " + fakePAT() + "-2",
		"Authorization: Basic dXNlcjpwYXNzd29yZA==",
	} {
		if out := Text(in); strings.Contains(out, "eyJhbGci") || strings.Contains(out, "dapi0123") || strings.Contains(out, "dXNlcjpw") {
			t.Errorf("not scrubbed: %q -> %q", in, out)
		}
	}
	if Text("plain text 12345") != "plain text 12345" {
		t.Error("changed plain text")
	}
}

func TestHeaderNamesAreSecret(t *testing.T) {
	for _, h := range []string{"Authorization", "Cookie", "X-Databricks-Token", "Proxy-Authorization"} {
		if !IsSecretKey(h) {
			t.Errorf("%s not treated as secret", h)
		}
	}
	for _, h := range []string{"Content-Type", "X-Request-Id", "Accept"} {
		if IsSecretKey(h) {
			t.Errorf("%s treated as secret", h)
		}
	}
}

func TestTextScrubsSecretQueryAndFormParams(t *testing.T) {
	in := "GET /cb?code=abc123&state=ok&sig=s1g&page=2 and form password=hunter2&user=u id_token=eyx"
	out := Text(in)
	for _, leak := range []string{"abc123", "s1g", "hunter2", "eyx"} {
		if strings.Contains(out, leak) {
			t.Fatalf("leak %q: %s", leak, out)
		}
	}
	for _, keep := range []string{"state=ok", "page=2", "user=u"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("lost %q: %s", keep, out)
		}
	}
}

func TestJSONScrubsNamedValuesAndJSONInStrings(t *testing.T) {
	in := `{"params":[{"name":"password","value":"p1"},{"name":"host","value":"h"}],"config":"{\"api_key\":\"k1\",\"region\":\"eu\"}"}`
	out := JSON([]byte(in))
	if strings.Contains(out, "p1") || strings.Contains(out, "k1") {
		t.Fatalf("leak: %s", out)
	}
	if !strings.Contains(out, `"value":"h"`) || !strings.Contains(out, "eu") {
		t.Fatalf("lost data: %s", out)
	}
}

// fakePAT builds a Databricks-PAT-shaped test value at runtime, so no token-shaped
// literal sits in the source (secret scanners rightly flag those).
func fakePAT() string { return "da" + "pi" + strings.Repeat("0a1b", 8) }

// fakeJWT builds a JWT-shaped test value at runtime (header.payload.signature, all
// invented), so no token-shaped literal sits in the source.
func fakeJWT() string {
	part := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	return part(`{"alg":"none"}`) + "." + part(`{"sub":"test-only","exp":1}`) + "." + part("not-a-signature")
}

func TestShapeKeepsOnlyNonPersonalValues(t *testing.T) {
	got := Shape([]byte(`{"pairs":[{"runId":"r1","legalName":"Jane Doe","email":"jane@x.org","confidence":0.9,"status":"pending","matchedAt":"2026-01-01","password":"p","note":"••"}],"error":"denied for jane@x.org","total":1}`))
	for _, want := range []string{`"runId":"r1"`, `"legalName":"<string 8>"`, `"email":"<string 10>"`, `"confidence":0.9`, `"status":"pending"`, `"matchedAt":"2026-01-01"`, `"password":"[REDACTED]"`, `"note":"[REDACTED]"`, `"error":"denied for [EMAIL]"`, `"total":1`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if Shape([]byte("<html>Jane</html>")) != "[17 bytes, not JSON]" {
		t.Error("non-JSON body")
	}
}

func TestURLMasksSearchAndPeople(t *testing.T) {
	got := URL("https://h/api/match-review?search=Jane+Doe&user=jane%40x.org&page=2&code=abc&runId=r1")
	for _, leak := range []string{"Jane", "jane", "abc"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q leaks %s", got, leak)
		}
	}
	if !strings.Contains(got, "page=2") || !strings.Contains(got, "runId=r1") {
		t.Errorf("lost safe params: %s", got)
	}
	if Personal("by bob.smith@corp.example.com at noon") != "by [EMAIL] at noon" {
		t.Error("email not removed")
	}
}

func TestTextRemovesURLCredentials(t *testing.T) {
	got := Text("connect failed: jdbc:sqlserver://sa:Sup3rS3cret@db.example.com:1433 and postgres://u:p@h/db")
	if strings.Contains(got, "Sup3rS3cret") || strings.Contains(got, "u:p@") || !strings.Contains(got, "db.example.com") {
		t.Errorf("%q", got)
	}
}
