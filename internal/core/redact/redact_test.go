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
