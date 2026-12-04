package client

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
)

func newTestClient(srv *httptest.Server) *Client {
	c := New(srv.URL, nil, srv.Client())
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestSuccessDecodesAndCarriesRequestID(t *testing.T) {
	var gotID, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID, gotUA = r.Header.Get("X-Request-Id"), r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", gotID)
		w.Write([]byte(`{"email":"a@b.c"}`))
	}))
	defer srv.Close()
	var out struct{ Email string }
	res, err := newTestClient(srv).Do(context.Background(), Request{Method: "GET", Path: "/api/me"}, &out)
	if err != nil || out.Email != "a@b.c" {
		t.Fatalf("%v %+v", err, out)
	}
	if !strings.HasPrefix(gotID, "icore-") || res.RequestID != gotID || !strings.HasPrefix(gotUA, "icore-cli/") {
		t.Fatalf("id %q res %q ua %q", gotID, res.RequestID, gotUA)
	}
}

func TestGETRetriesOn503ThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	var ids []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ids = append(ids, r.Header.Get("X-Request-Id"))
		if calls.Add(1) < 3 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if _, err := newTestClient(srv).Do(context.Background(), Request{Method: "GET", Path: "/x"}, nil); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d", calls.Load())
	}
	if ids[0] != ids[2] {
		t.Fatal("retries must reuse the request id")
	}
}

func TestPOSTIsNeverRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	_, err := newTestClient(srv).Do(context.Background(), Request{Method: "POST", Path: "/x", Body: map[string]int{"a": 1}}, nil)
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindRetryable || calls.Load() != 1 {
		t.Fatalf("err %v calls %d", err, calls.Load())
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		status int
		ctype  string
		body   string
		header map[string]string
		kind   Kind
		code   string
		msg    string
	}{
		{401, "application/json", `{"error":"Unauthorized"}`, nil, KindForbidden, "", "no active iCORE role"},
		{401, "application/json", `{}`, nil, KindAuth, "", "proxy did not accept"},
		{403, "application/json", `{"error":"Forbidden"}`, nil, KindForbidden, "", "Forbidden"},
		{404, "application/json", `{"error":"Not found"}`, nil, KindNotFound, "", "Not found"},
		{409, "application/json", `{"error":"busy","errorCode":"RUN_ALREADY_ACTIVE","activeRunId":"r1"}`, nil, KindConflict, "RUN_ALREADY_ACTIVE", "busy"},
		{409, "application/json", `{"error":"x","code":"NOT_LATEST"}`, nil, KindConflict, "NOT_LATEST", "x"},
		{400, "application/json", `{"error":"bad","details":[{"path":["a"]}]}`, nil, KindValidation, "", "bad"},
		{503, "text/html", `<html><title>App Not Available</title></html>`, nil, KindUnavailable, "", "not running"},
		{503, "application/json", `{"error":"warehouse starting"}`, nil, KindRetryable, "", "warehouse starting"},
		{502, "application/json", `{"error":"upstream","errorCode":"X"}`, nil, KindRetryable, "X", "upstream"},
		{302, "text/html", ``, map[string]string{"Location": "https://adb-1.azuredatabricks.net/login"}, KindAuth, "", "did not accept"},
		{500, "application/json", `{"error":"Internal server error"}`, nil, KindServer, "", "Internal server error"},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", c.ctype)
			w.Header().Set("X-Request-Id", "srv-123456789")
			for k, v := range c.header {
				w.Header().Set(k, v)
			}
			w.WriteHeader(c.status)
			w.Write([]byte(c.body))
		}))
		cl := newTestClient(srv)
		cl.MaxAttempts = 1
		_, err := cl.Do(context.Background(), Request{Method: "GET", Path: "/x"}, nil)
		srv.Close()
		var e *Error
		if !errors.As(err, &e) {
			t.Fatalf("%d: not an *Error: %v", c.status, err)
		}
		if e.Kind != c.kind || e.Code != c.code || !strings.Contains(e.Message, c.msg) || e.RequestID != "srv-123456789" {
			t.Errorf("%d %s: got kind=%s code=%s msg=%q rid=%s", c.status, c.body, e.Kind, e.Code, e.Message, e.RequestID)
		}
	}
}

func TestNetworkErrorIsRetryableKind(t *testing.T) {
	c := New("http://127.0.0.1:1", nil, http.DefaultClient)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	_, err := c.Do(context.Background(), Request{Method: "GET", Path: "/x"}, nil)
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindNetwork || !e.Retryable() {
		t.Fatalf("%v", err)
	}
}

func TestBackoffHonoursRetryAfterAndCap(t *testing.T) {
	if d := backoff(1, 3*time.Second); d < 3*time.Second {
		t.Fatalf("retry-after ignored: %s", d)
	}
	if d := backoff(10, 0); d > 20*time.Second {
		t.Fatalf("not capped: %s", d)
	}
	if parseRetryAfter("7") != 7*time.Second || parseRetryAfter("") != 0 {
		t.Fatal("parseRetryAfter")
	}
}

func TestRedactURL(t *testing.T) {
	got := redactURL("https://x/cb?code=abc&state=s&access_token=t&sig=s1g&id_token=i&page=2")
	if strings.Contains(got, "abc") || strings.Contains(got, "=t&") || strings.Contains(got, "s1g") || strings.Contains(got, "id_token=i") || !strings.Contains(got, "state=s") || !strings.Contains(got, "page=2") {
		t.Fatalf("redact: %s", got)
	}
}

func TestNoAppURL(t *testing.T) {
	_, err := New("", nil, http.DefaultClient).Do(context.Background(), Request{Method: "GET", Path: "/x"}, nil)
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindValidation || !strings.Contains(e.Hint, "icore init") {
		t.Fatalf("%v", err)
	}
}

func TestDebugLogsRedactCredentials(t *testing.T) {
	tok := fakeJWT()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "session=abc123")
		w.Write([]byte(`{"connectionId":"c1","password":"server-echo","rows":[{"name":"\u001b[31mx"}]}`))
	}))
	defer srv.Close()
	var log strings.Builder
	src, err := auth.Resolve("p", "", auth.Env{Token: tok}, nil, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	c := New(srv.URL, src, srv.Client())
	c.Debug, c.DebugBodies = &log, true
	req := Request{Method: "POST", Path: "/api/connectors", Body: map[string]any{"formValues": map[string]any{"password": "hunter2", "host": "h"}}}
	if _, err := c.Do(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	out := log.String()
	if !strings.Contains(out, "Authorization: [REDACTED]") {
		t.Fatalf("Authorization header not shown as redacted:\n%s", out)
	}
	for _, leak := range []string{tok[:24], "hunter2", "server-echo", "abc123", "\x1b"} {
		if strings.Contains(out, leak) {
			t.Fatalf("debug log leaks %q:\n%s", leak, out)
		}
	}
	if !strings.Contains(out, `"host":"<string 1>"`) || !strings.Contains(out, `"connectionId":"c1"`) || !strings.Contains(out, "Set-Cookie: [REDACTED]") {
		t.Fatalf("debug log missing expected detail:\n%s", out)
	}
}

func TestSensitiveBodyNeverLogged(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	var log strings.Builder
	c := New(srv.URL, nil, srv.Client())
	c.Debug, c.DebugBodies = &log, true
	body := map[string]any{"formValues": map[string]any{"oddlyNamedField": "the-secret-value"}}
	if _, err := c.Do(context.Background(), Request{Method: "POST", Path: "/api/connectors", Body: body, Sensitive: true}, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "the-secret-value") || !strings.Contains(log.String(), "[omitted: this request carries a secret]") {
		t.Fatalf("sensitive body logged:\n%s", log.String())
	}
}

// fakeJWT builds a JWT-shaped test value at runtime, so no token-shaped literal sits
// in the source.
func fakeJWT() string {
	part := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	return part(`{"alg":"none"}`) + "." + part(`{"sub":"test-only","exp":1}`) + "." + part("not-a-signature")
}

// TestDebugHidesPersonalData: by default --debug shows the shape of bodies, not the
// people and records in them; ICORE_DEBUG_BODIES=full shows values but still no
// emails or secrets.
func TestDebugHidesPersonalData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Forwarded-Email", "jane.doe@example.com")
		w.Write([]byte(`{"pairs":[{"runId":"r1","legalNameA":"Jane Doe Clinic","decidedBy":"jane.doe@example.com","confidence":0.91,"status":"pending","decidedAt":"2026-12-04T10:00:00Z"}],"total":1,"error":"denied for bob@example.org"}`))
	}))
	defer srv.Close()
	src, _ := auth.Resolve("p", "", auth.Env{Token: "t"}, nil, srv.Client())
	for _, full := range []bool{false, true} {
		var log strings.Builder
		c := New(srv.URL, src, srv.Client())
		c.Debug, c.DebugBodies, c.DebugFullBodies = &log, true, full
		if _, err := c.Do(context.Background(), Request{Method: "GET", Path: "/api/match-review", Query: url.Values{"search": {"Jane Doe"}, "page": {"2"}}}, nil); err != nil {
			t.Fatal(err)
		}
		out := log.String()
		for _, leak := range []string{"jane.doe@example.com", "bob@example.org", "Jane+Doe", "Jane%20Doe", "Jane Doe&"} {
			if strings.Contains(out, leak) {
				t.Errorf("full=%v: debug log leaks %q: %s", full, leak, out)
			}
		}
		if !full && strings.Contains(out, "Jane Doe Clinic") {
			t.Errorf("record data in the default debug log: %s", out)
		}
		for _, want := range []string{`"runId":"r1"`, `"confidence":0.91`, `"status":"pending"`, `"decidedAt":"2026-12-04T10:00:00Z"`, "page=2", "[EMAIL]"} {
			if !strings.Contains(out, want) {
				t.Errorf("full=%v: debug log lacks %s: %s", full, want, out)
			}
		}
	}
}
