package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
	got := redactURL("https://x/cb?code=abc&state=s&access_token=t")
	if strings.Contains(got, "abc") || strings.Contains(got, "=t") || !strings.Contains(got, "state=s") {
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
