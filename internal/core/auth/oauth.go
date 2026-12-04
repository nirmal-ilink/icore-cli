// Package auth signs users in to the Databricks workspace that hosts iCORE and hands
// out access tokens for the iCORE app.
//
// iCORE trusts the identity the Databricks Apps proxy injects, and that proxy accepts a
// Databricks OAuth access token on the app's /api routes. So icore signs in to the
// workspace (OAuth 2.0 authorization code + PKCE with a public client, no secret), or
// uses a service principal's client credentials in CI, and sends the token to the app.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/oauth2"
)

// Scopes requested for user sign-in. offline_access yields a refresh token.
var Scopes = []string{"all-apis", "offline_access"}

// RedirectPort is the loopback port registered for the databricks-cli public client.
const RedirectPort = 8020

// Endpoints are the workspace's OAuth endpoints.
type Endpoints struct {
	AuthURL  string `json:"authorization_endpoint"`
	TokenURL string `json:"token_endpoint"`
}

// Discover reads the workspace's OAuth metadata, falling back to the documented paths.
func Discover(ctx context.Context, hc *http.Client, host string) (Endpoints, error) {
	fallback := Endpoints{AuthURL: host + "/oidc/v1/authorize", TokenURL: host + "/oidc/v1/token"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/oidc/.well-known/oauth-authorization-server", nil)
	if err != nil {
		return fallback, err
	}
	res, err := hc.Do(req)
	if err != nil {
		return fallback, fmt.Errorf("cannot reach %s: %w", host, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fallback, nil
	}
	var e Endpoints
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&e); err != nil || e.AuthURL == "" || e.TokenURL == "" {
		return fallback, nil
	}
	// The codes, verifier and refresh tokens go to these endpoints: accept them only on
	// the workspace host itself, over https (loopback http allowed for tests).
	if !sameOrigin(e.AuthURL, host) || !sameOrigin(e.TokenURL, host) {
		return fallback, nil
	}
	return e, nil
}

func sameOrigin(endpoint, host string) bool {
	eu, err1 := url.Parse(endpoint)
	hu, err2 := url.Parse(host)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(eu.Scheme, hu.Scheme) && strings.EqualFold(eu.Host, hu.Host) &&
		(eu.Scheme == "https" || hu.Hostname() == "127.0.0.1" || hu.Hostname() == "localhost")
}

func oauthConfig(e Endpoints, clientID string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:    clientID,
		Endpoint:    oauth2.Endpoint{AuthURL: e.AuthURL, TokenURL: e.TokenURL, AuthStyle: oauth2.AuthStyleInParams},
		RedirectURL: fmt.Sprintf("http://localhost:%d", RedirectPort),
		Scopes:      Scopes,
	}
}

// LoginOptions configure an interactive sign-in.
type LoginOptions struct {
	Host     string
	ClientID string
	HTTP     *http.Client
	// NoBrowser prints the sign-in URL instead of opening a browser, and also accepts
	// the final redirect URL pasted on In (for SSH sessions and other machines).
	NoBrowser   bool
	OpenBrowser func(string) error
	In          io.Reader
	Out         io.Writer // prompts and the URL; stderr
	Timeout     time.Duration
}

type authResult struct {
	code, state string
	err         error
}

// noRedirect returns a copy of hc that never follows redirects: OAuth requests carry
// codes, verifiers, refresh tokens and secrets, which must not be replayed elsewhere.
func noRedirect(hc *http.Client) *http.Client {
	c := *hc
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// Login runs the authorization-code + PKCE flow and returns the new credential.
func Login(ctx context.Context, o LoginOptions) (*Credential, error) {
	if o.Timeout == 0 {
		o.Timeout = 5 * time.Minute
	}
	if err := CheckWorkspaceHost(o.Host); err != nil {
		return nil, err
	}
	o.HTTP = noRedirect(o.HTTP)
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()

	ends, err := Discover(ctx, o.HTTP, o.Host)
	if err != nil {
		return nil, err
	}
	cfg := oauthConfig(ends, o.ClientID)
	verifier := oauth2.GenerateVerifier()
	state := randomString(24)
	authURL := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))

	results := make(chan authResult, 2)

	// Loopback listener. Required for the browser flow; best effort with --no-browser
	// (if the browser runs on this machine, its redirect lands here).
	ln, lnErr := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", RedirectPort))
	if lnErr != nil && !o.NoBrowser {
		return nil, fmt.Errorf("port %d is busy (another sign-in in progress?): %w; close it, or use --no-browser", RedirectPort, lnErr)
	}
	if lnErr == nil {
		if ln6, err := net.Listen("tcp", fmt.Sprintf("[::1]:%d", RedirectPort)); err == nil {
			ln = &multiListener{primary: ln, extra: ln6}
		}
		srv := &http.Server{
			ReadHeaderTimeout: 10 * time.Second,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if q.Get("state") == "" && q.Get("code") == "" && q.Get("error") == "" {
					http.NotFound(w, r)
					return
				}
				// Only the browser returning from this sign-in knows the state. Anything
				// else (a web page poking localhost) is answered and ignored, so it can
				// neither complete nor abort the sign-in.
				if q.Get("state") != state {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprintf(w, page, "Not this sign-in", "This link does not belong to the sign-in icore is waiting for.")
					return
				}
				res := resultFromQuery(q)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				if res.err != nil {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprintf(w, page, "Sign-in failed", html.EscapeString(res.err.Error()))
				} else {
					fmt.Fprintf(w, page, "Signed in to icore", "You can close this tab and return to the terminal.")
				}
				select {
				case results <- res:
				default:
				}
			}),
		}
		go func() { _ = srv.Serve(ln) }()
		defer srv.Close()
	}

	if o.NoBrowser || o.OpenBrowser == nil {
		fmt.Fprintf(o.Out, "Open this URL in a browser on any machine and sign in:\n\n  %s\n\n", authURL)
		fmt.Fprintf(o.Out, "Your browser then goes to http://localhost:%d/?code=... . If that page does not load,\ncopy its full address from the address bar and paste it here: ", RedirectPort)
		if o.In != nil {
			go func() {
				line, err := readLine(o.In)
				if err != nil {
					return
				}
				u, err := url.Parse(strings.TrimSpace(line))
				if err != nil {
					results <- authResult{err: fmt.Errorf("that is not a URL")}
					return
				}
				results <- resultFromQuery(u.Query())
			}()
		}
	} else {
		fmt.Fprintf(o.Out, "Opening your browser to sign in to %s ...\nIf it does not open, visit:\n  %s\n", o.Host, authURL)
		if !sameOrigin(authURL, o.Host) {
			return nil, fmt.Errorf("refusing to open %q: it is not on the workspace host", authURL)
		}
		if err := o.OpenBrowser(authURL); err != nil {
			fmt.Fprintf(o.Out, "(could not open a browser: %v)\n", err)
		}
	}

	var res authResult
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		return nil, fmt.Errorf("sign-in did not finish within %s", o.Timeout)
	case res = <-results:
	}
	if res.err != nil {
		return nil, res.err
	}
	if res.state != state {
		return nil, errors.New("sign-in response did not match this request (state mismatch); try again")
	}
	tok, err := cfg.Exchange(context.WithValue(ctx, oauth2.HTTPClient, o.HTTP), res.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("exchanging the sign-in code: %w", sanitizeOAuthError(err))
	}
	return &Credential{
		Kind:         KindOAuth,
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		Expiry:       tok.Expiry,
		Host:         o.Host,
		ClientID:     o.ClientID,
	}, nil
}

func resultFromQuery(q url.Values) authResult {
	if e := q.Get("error"); e != "" {
		desc := q.Get("error_description")
		if desc == "" {
			desc = e
		}
		return authResult{err: fmt.Errorf("the workspace refused the sign-in: %s", Printable(desc))}
	}
	code := q.Get("code")
	if code == "" {
		return authResult{err: errors.New("the URL has no sign-in code")}
	}
	return authResult{code: code, state: q.Get("state")}
}

// Refresh exchanges a refresh token for a new access token.
func Refresh(ctx context.Context, hc *http.Client, c *Credential) (*Credential, error) {
	if c.RefreshToken == "" {
		return nil, errors.New("the stored credential cannot be refreshed")
	}
	if err := CheckWorkspaceHost(c.Host); err != nil {
		return nil, err
	}
	hc = noRedirect(hc)
	ends, err := Discover(ctx, hc, c.Host)
	if err != nil {
		return nil, err
	}
	cfg := oauthConfig(ends, c.ClientID)
	src := cfg.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, hc), &oauth2.Token{RefreshToken: c.RefreshToken, Expiry: time.Unix(1, 0)})
	tok, err := src.Token()
	if err != nil {
		return nil, sanitizeOAuthError(err)
	}
	n := *c
	n.AccessToken, n.Expiry = tok.AccessToken, tok.Expiry
	if tok.RefreshToken != "" {
		n.RefreshToken = tok.RefreshToken
	}
	return &n, nil
}

// ClientCredentials gets a token for a service principal (OAuth M2M).
func ClientCredentials(ctx context.Context, hc *http.Client, host, clientID, clientSecret string) (*oauth2.Token, error) {
	if err := CheckWorkspaceHost(host); err != nil {
		return nil, err
	}
	hc = noRedirect(hc)
	ends, err := Discover(ctx, hc, host)
	if err != nil {
		return nil, err
	}
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {"all-apis"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ends.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(clientID), url.QueryEscape(clientSecret))
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body)
	if res.StatusCode != http.StatusOK || body.AccessToken == "" {
		msg := body.Description
		if msg == "" {
			msg = body.Error
		}
		if msg == "" {
			msg = res.Status
		}
		return nil, fmt.Errorf("service principal sign-in failed: %s", Printable(msg))
	}
	return &oauth2.Token{AccessToken: body.AccessToken, Expiry: time.Now().Add(time.Duration(body.ExpiresIn) * time.Second)}, nil
}

// JWTExpiry reads the exp claim of a JWT without verifying it (display only).
func JWTExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Exp float64 `json:"exp"`
	}
	if json.Unmarshal(b, &claims) != nil || claims.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(int64(claims.Exp), 0)
}

// sanitizeOAuthError keeps the OAuth error code and description but drops the raw
// response body, which can echo request parameters.
func sanitizeOAuthError(err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		msg := re.ErrorCode
		if re.ErrorDescription != "" {
			msg += ": " + re.ErrorDescription
		}
		if msg == "" && re.Response != nil {
			msg = re.Response.Status
		}
		return errors.New(Printable(msg))
	}
	return err
}

// Printable removes control characters (terminal escape sequences included) from
// text that came from a server, so it cannot rewrite the user's terminal.
func Printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == utf8.RuneError {
			continue // invalid UTF-8 (e.g. a lone 0x9b, the 8-bit CSI)
		}
		if unicode.Is(unicode.Cf, r) || r == 0x2028 || r == 0x2029 {
			continue // bidi overrides, zero-width and line-separator characters
		}
		if r == '\n' || r == '\t' || (r >= 0x20 && r != 0x7f && !(r >= 0x80 && r < 0xa0)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func readLine(r io.Reader) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n == 1 {
			if buf[0] == '\n' {
				return sb.String(), nil
			}
			sb.WriteByte(buf[0])
			if sb.Len() > 16<<10 {
				return "", errors.New("line too long")
			}
		}
		if err != nil {
			if sb.Len() > 0 {
				return sb.String(), nil
			}
			return "", err
		}
	}
}

const page = `<!doctype html><meta charset="utf-8"><title>icore</title>
<body style="font:16px system-ui,sans-serif;max-width:32rem;margin:15vh auto;color:#1f2328">
<h1 style="font-size:1.25rem">%s</h1><p>%s</p></body>`
