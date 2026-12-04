// Package client is the HTTP layer every iCORE call goes through: authentication,
// request ids, retries, TLS settings, debug logging with secrets removed, and one
// error type for every failure.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/redact"
)

// NewHTTP returns an http.Client with TLS verification always on, optional extra CA
// certificates (PEM file) and the HTTPS_PROXY / NO_PROXY environment honoured.
func NewHTTP(caCertFile string, timeout time.Duration) (*http.Client, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if caCertFile != "" {
		pem, err := os.ReadFile(caCertFile) // #nosec G304 -- the user names this file (--ca-cert)
		if err != nil {
			return nil, fmt.Errorf("reading CA certificates: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s contains no PEM certificates", caCertFile)
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyFromEnvironment
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}

// Kind classifies a failure; the CLI maps it to an exit code.
type Kind string

const (
	KindAuth        Kind = "auth"        // 401, or the proxy sent us to a sign-in page
	KindForbidden   Kind = "forbidden"   // 403
	KindNotFound    Kind = "not_found"   // 404
	KindConflict    Kind = "conflict"    // 409
	KindValidation  Kind = "validation"  // 400, 422
	KindRetryable   Kind = "retryable"   // 429, 502, 503, 504
	KindUnavailable Kind = "unavailable" // the Databricks app is stopped or starting
	KindServer      Kind = "server"      // other 5xx
	KindNetwork     Kind = "network"     // DNS, TCP, TLS, timeout
)

// Error is any failed iCORE call.
type Error struct {
	Kind      Kind
	Status    int
	Code      string // iCORE's errorCode / code, when present
	Message   string
	Hint      string
	RequestID string
	Details   json.RawMessage

	retryAfter time.Duration
}

func (e *Error) Error() string { return e.Message }

// Retryable reports whether repeating the same call may succeed.
func (e *Error) Retryable() bool {
	return e.Kind == KindRetryable || e.Kind == KindUnavailable || e.Kind == KindNetwork
}

// Client calls one iCORE deployment.
type Client struct {
	BaseURL   string
	Source    *auth.Source
	HTTP      *http.Client
	UserAgent string
	// Debug, when set, receives one line per request and response (--verbose).
	Debug io.Writer
	// DebugBodies adds redacted headers and truncated bodies (--debug): their shape
	// only, without personal data, unless DebugFullBodies is set.
	DebugBodies bool
	// DebugFullBodies logs whole bodies (secrets and emails still removed).
	DebugFullBodies bool
	// MaxAttempts bounds retries of safe requests (GET); default 3.
	MaxAttempts int
	// sleep is replaced in tests.
	sleep func(context.Context, time.Duration) error
}

// New returns a client with defaults.
func New(baseURL string, src *auth.Source, hc *http.Client) *Client {
	return &Client{
		BaseURL:     strings.TrimRight(baseURL, "/"),
		Source:      src,
		HTTP:        hc,
		UserAgent:   "icore-cli/" + buildinfo.Version,
		MaxAttempts: 3,
	}
}

// Request describes one call.
type Request struct {
	Method string
	Path   string // e.g. /api/me
	Query  url.Values
	Body   any // marshalled as JSON when not nil
	// Idempotent marks a non-GET call that is safe to retry.
	Idempotent bool
	// Sensitive keeps the request body out of --debug logs entirely (it carries a secret).
	Sensitive bool
}

// Response is a successful call.
type Response struct {
	Status    int
	Header    http.Header
	Body      []byte
	RequestID string
}

// Do sends the request and decodes a JSON response into out (when out is not nil).
func (c *Client) Do(ctx context.Context, r Request, out any) (*Response, error) {
	if c.BaseURL == "" {
		return nil, &Error{Kind: KindValidation, Message: "no iCORE app URL is configured", Hint: "run: icore init  (or pass --app-url / set ICORE_APP_URL)"}
	}
	var payload []byte
	if r.Body != nil {
		var err error
		if payload, err = json.Marshal(r.Body); err != nil {
			return nil, err
		}
	}
	u := c.BaseURL + r.Path
	if len(r.Query) > 0 {
		u += "?" + r.Query.Encode()
	}
	retrySafe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Idempotent
	attempts := c.MaxAttempts
	if attempts < 1 || !retrySafe {
		attempts = 1
	}
	requestID := NewRequestID()
	refreshed := false

	for attempt := 1; ; attempt++ {
		resp, err := c.once(ctx, r.Method, u, payload, requestID, r.Sensitive)
		if err == nil {
			if out != nil && len(resp.Body) > 0 {
				if err := json.Unmarshal(resp.Body, out); err != nil {
					return resp, &Error{Kind: KindServer, Status: resp.Status, Message: "the server returned a response icore could not read", RequestID: resp.RequestID}
				}
			}
			return resp, nil
		}
		var ae *Error
		if !errors.As(err, &ae) {
			return nil, err
		}
		// An expired or revoked token: renew once and retry, whatever the method,
		// because the request never reached iCORE.
		if ae.Kind == KindAuth && !refreshed && c.Source != nil && c.Source.Refreshable() {
			refreshed = true
			if c.Source.ForceRefresh(ctx) == nil {
				attempt--
				continue
			}
		}
		if !ae.Retryable() || attempt >= attempts {
			return nil, ae
		}
		wait := backoff(attempt, ae.retryAfter)
		c.debugf("retrying in %s (attempt %d of %d)", wait.Round(time.Millisecond), attempt+1, attempts)
		if err := c.wait(ctx, wait); err != nil {
			return nil, ae
		}
	}
}

func (c *Client) wait(ctx context.Context, d time.Duration) error {
	if c.sleep != nil {
		return c.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) once(ctx context.Context, method, u string, payload []byte, requestID string, sensitive bool) (*Response, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Request-Id", requestID)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Source != nil {
		tok, err := c.Source.Token(ctx)
		if err != nil {
			return nil, &Error{Kind: KindAuth, Message: err.Error(), Hint: "run: icore auth login"}
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	start := time.Now()
	c.debugf("> %s %s (request id %s)", method, redactURL(u), requestID)
	if c.DebugBodies {
		c.debugHeaders(">", req.Header)
		switch {
		case payload != nil && sensitive:
			c.debugf(">   body: [omitted: this request carries a secret]")
		case payload != nil:
			c.debugf(">   body: %s", truncate(c.debugBody(payload), 4096))
		}
	}
	res, err := hc.Do(req)
	if err != nil {
		c.debugf("< network error after %s: %s", time.Since(start).Round(time.Millisecond), redact.Text(redactURL(err.Error())))
		return nil, networkError(err, requestID)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, networkError(err, requestID)
	}
	if len(data) > maxBody {
		return nil, &Error{Kind: KindServer, Status: res.StatusCode, RequestID: requestID,
			Message: fmt.Sprintf("the response is larger than %d MiB; narrow the request", maxBody>>20)}
	}
	rid := res.Header.Get("X-Request-Id")
	if rid == "" {
		rid = requestID
	}
	c.debugf("< %d %s in %s (request id %s, %d bytes)", res.StatusCode, http.StatusText(res.StatusCode), time.Since(start).Round(time.Millisecond), rid, len(data))
	if c.DebugBodies {
		c.debugHeaders("<", res.Header)
		c.debugf("<   body: %s", truncate(c.debugBody(data), 2048))
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return &Response{Status: res.StatusCode, Header: res.Header, Body: data, RequestID: rid}, nil
	}
	return nil, classify(res, data, rid)
}

// debugHeaders logs header names and values, with every credential-bearing header redacted.
func (c *Client) debugHeaders(dir string, h http.Header) {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := strings.Join(h.Values(k), ", ")
		if redact.IsSecretKey(k) || strings.EqualFold(k, "Set-Cookie") {
			v = "[REDACTED]"
		}
		c.debugf("%s   %s: %s", dir, k, redact.Personal(redactURL(v)))
	}
}

// debugBody is a body as --debug shows it: its shape without personal data, or with
// DebugFullBodies (ICORE_DEBUG_BODIES=full) the whole body with secrets and email
// addresses removed.
func (c *Client) debugBody(b []byte) string {
	if c.DebugFullBodies {
		return redact.Personal(redact.JSON(b))
	}
	return redact.Shape(b)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + fmt.Sprintf("... (%d more bytes)", len(s)-n)
}

func (c *Client) debugf(format string, a ...any) {
	if c.Debug != nil {
		line := fmt.Sprintf(format, a...)
		// Never let server text drive the terminal, even in debug output.
		line = strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
				return ' '
			}
			return r
		}, line)
		fmt.Fprintln(c.Debug, "[debug] "+line)
	}
}

// classify turns a non-2xx response into an Error.
func classify(res *http.Response, data []byte, rid string) error {
	e := &Error{Status: res.StatusCode, RequestID: rid}
	var body struct {
		Error     string          `json:"error"`
		ErrorCode string          `json:"errorCode"`
		Code      string          `json:"code"`
		Message   string          `json:"message"`
		Details   json.RawMessage `json:"details"`
		Issues    json.RawMessage `json:"issues"`
	}
	isJSON := strings.Contains(res.Header.Get("Content-Type"), "json") && json.Unmarshal(data, &body) == nil
	if isJSON {
		e.Message = redact.Text(firstNonEmpty(body.Error, body.Message))
		e.Code = firstNonEmpty(body.ErrorCode, body.Code)
		if len(body.Details) > 0 {
			e.Details = body.Details
		} else if len(body.Issues) > 0 {
			e.Details = body.Issues
		}
	}
	switch {
	case res.StatusCode >= 300 && res.StatusCode < 400:
		e.Kind = KindAuth
		e.Message = "the iCORE app did not accept the credential (it redirected to a sign-in page)"
		e.Hint = "run: icore auth login"
	case res.StatusCode == http.StatusUnauthorized && isJSON && body.Error != "":
		// iCORE itself answered: the Databricks Apps proxy accepted the token, but iCORE
		// has no active role for this identity (no platform_users row, deactivated, or
		// no er-* workspace group).
		e.Kind = KindForbidden
		e.Message = "signed in to Databricks, but iCORE does not give this identity access (no active iCORE role)"
		e.Hint = "ask an iCORE Admin to add you on the Users page; a service principal also needs CAN USE on the app"
	case res.StatusCode == http.StatusUnauthorized:
		e.Kind = KindAuth
		e.Message = "the Databricks Apps proxy did not accept the token (not signed in, expired, or missing permission)"
		e.Hint = "run: icore auth login; a service principal needs the workspace-access entitlement and CAN USE on the app"
	case res.StatusCode == http.StatusForbidden:
		e.Kind = KindForbidden
		e.Message = firstNonEmpty(e.Message, "your iCORE role does not allow this")
		e.Hint = "check your role with: icore auth status"
		if !isJSON {
			e.Hint = "you may lack CAN USE permission on the Databricks app, or your account has no iCORE role; ask an iCORE Admin"
		}
	case res.StatusCode == http.StatusNotFound:
		e.Kind = KindNotFound
		e.Message = firstNonEmpty(e.Message, "not found")
	case res.StatusCode == http.StatusConflict:
		e.Kind = KindConflict
		e.Message = firstNonEmpty(e.Message, "conflict")
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnprocessableEntity:
		e.Kind = KindValidation
		e.Message = firstNonEmpty(e.Message, "the request was rejected as invalid")
	case res.StatusCode == http.StatusServiceUnavailable && appNotAvailable(data):
		e.Kind = KindUnavailable
		e.Message = "the iCORE app is not running (Databricks Apps: App Not Available)"
		e.Hint = "it may be stopped or still starting; a workspace admin can start it under Compute > Apps"
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusBadGateway ||
		res.StatusCode == http.StatusServiceUnavailable || res.StatusCode == http.StatusGatewayTimeout:
		e.Kind = KindRetryable
		e.Message = firstNonEmpty(e.Message, fmt.Sprintf("the server is busy or temporarily unavailable (HTTP %d)", res.StatusCode))
	default:
		e.Kind = KindServer
		e.Message = firstNonEmpty(e.Message, fmt.Sprintf("the server returned HTTP %d", res.StatusCode))
	}
	if ra := parseRetryAfter(res.Header.Get("Retry-After")); ra > 0 {
		e.retryAfter = ra
	}
	return e
}

var appNotAvailableRe = regexp.MustCompile(`(?i)app not available`)

func appNotAvailable(data []byte) bool {
	if len(data) > 256<<10 {
		data = data[:256<<10]
	}
	return appNotAvailableRe.Match(data)
}

func networkError(err error, rid string) error {
	e := &Error{Kind: KindNetwork, RequestID: rid, Message: err.Error()}
	var ue *url.Error
	if errors.As(err, &ue) {
		e.Message = redact.Text(ue.Err.Error())
	}
	var certErr *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	switch {
	case errors.As(err, &certErr), errors.As(err, &unknownAuth):
		e.Message = "TLS certificate verification failed: " + e.Message
		e.Hint = "behind a TLS-inspecting proxy? pass --ca-cert <pem> or set ICORE_CA_CERT"
	case errors.Is(err, context.DeadlineExceeded):
		e.Message = "the request timed out"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		e.Hint = "check the app URL (icore config get app_url) and your network"
	}
	return e
}

// backoff is exponential with full jitter, at least Retry-After, capped at 20 s.
func backoff(attempt int, retryAfter time.Duration) time.Duration {
	base := 500 * time.Millisecond * time.Duration(math.Pow(2, float64(attempt-1)))
	d := time.Duration(mrand.Int64N(int64(base))) + base/2 // #nosec G404 -- retry jitter, not a secret
	if retryAfter > d {
		d = retryAfter
	}
	if d > 20*time.Second {
		d = 20 * time.Second
	}
	return d
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

// maxBody bounds one response; larger ones are an error, never silently cut.
const maxBody = 64 << 20

// NewRequestID returns a fresh correlation id.
func NewRequestID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "icore-" + hex.EncodeToString(b)
}

// redactURL hides credential-like query parameters (the shared rule in package redact).
func redactURL(u string) string { return redact.URL(u) }

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
