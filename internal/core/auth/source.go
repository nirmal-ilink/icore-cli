package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Method names how the current command authenticates.
type Method string

const (
	MethodEnvToken Method = "env-token" // ICORE_TOKEN
	MethodM2M      Method = "service-principal"
	MethodStored   Method = "stored" // icore auth login / --with-token
)

// ErrNotSignedIn means no credential source is available.
var ErrNotSignedIn = errors.New("not signed in")

// Source hands out a valid access token, refreshing and persisting it when needed.
type Source struct {
	Method  Method
	Profile string
	Host    string
	store   Store
	hc      *http.Client

	mu   sync.Mutex
	cred *Credential
	// m2m
	clientID, clientSecret string
}

// Env are the environment variables that select a non-interactive credential.
type Env struct {
	Token        string // ICORE_TOKEN
	ClientID     string // ICORE_CLIENT_ID
	ClientSecret string // ICORE_CLIENT_SECRET
}

// EnvFromOS reads Env from the process environment.
func EnvFromOS() Env {
	return Env{Token: os.Getenv("ICORE_TOKEN"), ClientID: os.Getenv("ICORE_CLIENT_ID"), ClientSecret: os.Getenv("ICORE_CLIENT_SECRET")}
}

// Resolve picks the credential source: ICORE_TOKEN, then a service principal
// (ICORE_CLIENT_ID + ICORE_CLIENT_SECRET), then the profile's stored credential.
func Resolve(profile, host string, env Env, store Store, hc *http.Client) (*Source, error) {
	s := &Source{Profile: profile, Host: host, store: store, hc: hc}
	switch {
	case env.Token != "":
		s.Method = MethodEnvToken
		s.cred = &Credential{Kind: KindToken, AccessToken: env.Token, Expiry: JWTExpiry(env.Token), Host: host}
		return s, nil
	case env.ClientID != "" || env.ClientSecret != "":
		if env.ClientID == "" || env.ClientSecret == "" {
			return nil, errors.New("set both ICORE_CLIENT_ID and ICORE_CLIENT_SECRET for service principal sign-in")
		}
		if host == "" {
			return nil, errors.New("service principal sign-in needs the workspace host (--host, ICORE_HOST or the profile's host)")
		}
		if err := CheckWorkspaceHost(host); err != nil {
			return nil, err
		}
		s.Method, s.clientID, s.clientSecret = MethodM2M, env.ClientID, env.ClientSecret
		return s, nil
	}
	if store == nil {
		return nil, ErrNotSignedIn
	}
	c, err := store.Get(profile)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotSignedIn
	}
	if err != nil {
		return nil, err
	}
	s.Method, s.cred = MethodStored, c
	// The stored credential was issued by c.Host; never pair it with another host.
	if s.Host == "" || !strings.EqualFold(s.Host, c.Host) {
		s.Host = c.Host
	}
	return s, nil
}

// BindApp records the app a stored credential is used with, if it has none yet.
func (s *Source) BindApp(appURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Method != MethodStored || s.cred == nil || s.cred.AppURL != "" {
		return nil
	}
	n := *s.cred
	n.AppURL = appURL
	if err := s.store.Set(s.Profile, &n); err != nil {
		return err
	}
	s.cred = &n
	return nil
}

// BoundApp is the app URL a stored credential was made for ("" if not bound).
func (s *Source) BoundApp() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Method != MethodStored || s.cred == nil {
		return ""
	}
	return s.cred.AppURL
}

// refreshMargin renews tokens that expire within this window.
const refreshMargin = 2 * time.Minute

// Token returns a usable access token.
func (s *Source) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.Method {
	case MethodM2M:
		if s.cred != nil && time.Until(s.cred.Expiry) > refreshMargin {
			return s.cred.AccessToken, nil
		}
		tok, err := ClientCredentials(ctx, s.hc, s.Host, s.clientID, s.clientSecret)
		if err != nil {
			return "", err
		}
		s.cred = &Credential{Kind: KindToken, AccessToken: tok.AccessToken, Expiry: tok.Expiry, Host: s.Host}
		return tok.AccessToken, nil
	case MethodEnvToken:
		return s.cred.AccessToken, nil
	}
	c := s.cred
	if c.Expiry.IsZero() || time.Until(c.Expiry) > refreshMargin {
		return c.AccessToken, nil
	}
	if c.Kind != KindOAuth || c.RefreshToken == "" {
		return "", fmt.Errorf("the stored token for profile %q has expired; run: icore auth login --profile %s", s.Profile, s.Profile)
	}
	unlock, err := lockProfile(ctx, s.Profile)
	if err != nil {
		return "", err
	}
	defer unlock()
	// Another process may have renewed it while we waited for the lock.
	if latest, err := s.store.Get(s.Profile); err == nil && time.Until(latest.Expiry) > refreshMargin {
		s.cred = latest
		return latest.AccessToken, nil
	} else if err == nil {
		c = latest
	}
	n, err := Refresh(ctx, s.hc, c)
	if err != nil {
		return "", fmt.Errorf("refreshing the sign-in for profile %q failed (%v); run: icore auth login --profile %s", s.Profile, err, s.Profile)
	}
	if err := s.store.Set(s.Profile, n); err != nil {
		return "", fmt.Errorf("saving the refreshed token: %w", err)
	}
	s.cred = n
	return n.AccessToken, nil
}

// ForceRefresh renews a stored OAuth credential now (used after a 401).
func (s *Source) ForceRefresh(ctx context.Context) error {
	s.mu.Lock()
	if s.Method == MethodM2M {
		s.cred = nil
		s.mu.Unlock()
		return nil
	}
	if s.Method != MethodStored || s.cred.Kind != KindOAuth || s.cred.RefreshToken == "" {
		s.mu.Unlock()
		return errors.New("credential cannot be refreshed")
	}
	s.cred.Expiry = time.Unix(1, 0)
	s.mu.Unlock()
	_, err := s.Token(ctx)
	return err
}

// Expiry reports when the current access token expires (zero if unknown).
func (s *Source) Expiry() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cred == nil {
		return time.Time{}
	}
	return s.cred.Expiry
}

// Refreshable reports whether the credential renews itself.
func (s *Source) Refreshable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Method == MethodM2M || (s.cred != nil && s.cred.Kind == KindOAuth && s.cred.RefreshToken != "")
}

// StillStored reports an error when a stored credential has been removed since the
// Source was built (icore auth logout in another process). Other methods always pass.
func (s *Source) StillStored() error {
	if s.Method != MethodStored || s.store == nil {
		return nil
	}
	if _, err := s.store.Get(s.Profile); err != nil {
		return fmt.Errorf("the sign-in for profile %q is no longer stored: %w", s.Profile, err)
	}
	return nil
}
