package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
)

// Kind is how a stored credential was obtained.
type Kind string

const (
	KindOAuth Kind = "oauth" // browser sign-in; refreshable
	KindToken Kind = "token" // pasted with --with-token; not refreshable
)

// Credential is what icore keeps per profile. It never appears in config files or logs.
type Credential struct {
	Kind         Kind      `json:"kind"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expiry       time.Time `json:"expiry,omitempty"`
	Host         string    `json:"host"`
	ClientID     string    `json:"client_id,omitempty"`
	// AppURL is the iCORE app the credential was made for; it is never sent elsewhere.
	AppURL string `json:"app_url,omitempty"`
}

// Store keeps credentials per profile.
type Store interface {
	Get(profile string) (*Credential, error)
	Set(profile string, c *Credential) error
	Delete(profile string) error
	// Name is "keychain" or "file", for status output.
	Name() string
}

// ErrNotFound means no credential is stored for the profile.
var ErrNotFound = errors.New("no stored credential")

const keyringService = "icore-cli"

// keyringStore uses the OS keychain: macOS Keychain, Windows Credential Manager,
// Linux Secret Service. Access and refresh tokens are separate items because
// Windows limits one credential to 2,560 bytes.
type keyringStore struct{}

func (keyringStore) Name() string { return "keychain" }

func (keyringStore) Get(profile string) (*Credential, error) {
	meta, err := keyring.Get(keyringService, profile+"/meta")
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c := &Credential{}
	if err := json.Unmarshal([]byte(meta), c); err != nil {
		return nil, fmt.Errorf("stored credential for %q is unreadable; run icore auth login again", profile)
	}
	if c.AccessToken, err = keyring.Get(keyringService, profile+"/access"); err != nil {
		return nil, ErrNotFound
	}
	if rt, err := keyring.Get(keyringService, profile+"/refresh"); err == nil {
		c.RefreshToken = rt
	}
	return c, nil
}

func (keyringStore) Set(profile string, c *Credential) error {
	meta := *c
	meta.AccessToken, meta.RefreshToken = "", ""
	b, _ := json.Marshal(meta) // #nosec G117 -- tokens are blanked in meta; they go to separate keychain items
	if err := keyring.Set(keyringService, profile+"/access", c.AccessToken); err != nil {
		return err
	}
	if c.RefreshToken != "" {
		if err := keyring.Set(keyringService, profile+"/refresh", c.RefreshToken); err != nil {
			return err
		}
	} else {
		_ = keyring.Delete(keyringService, profile+"/refresh")
	}
	return keyring.Set(keyringService, profile+"/meta", string(b))
}

func (keyringStore) Delete(profile string) error {
	var firstErr error
	for _, item := range []string{"/meta", "/access", "/refresh"} {
		if err := keyring.Delete(keyringService, profile+item); err != nil && !errors.Is(err, keyring.ErrNotFound) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// fileStore is the fallback: <state dir>/credentials.json, readable only by the owner.
type fileStore struct {
	path string
	mu   sync.Mutex
}

func (s *fileStore) Name() string { return "file" }

func (s *fileStore) load() (map[string]*Credential, error) {
	all := map[string]*Credential{}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("%s is unreadable; delete it and sign in again", s.path)
	}
	return all, nil
}

func (s *fileStore) save(all map[string]*Credential) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	// #nosec G117 -- this is the credential store itself: an owner-only file, used only when no OS keychain exists
	b, _ := json.MarshalIndent(all, "", "  ")
	// A fresh, exclusively created temp file: a planted file or link with a fixed
	// name could otherwise keep weak permissions or redirect the write.
	f, err := os.CreateTemp(filepath.Dir(s.path), ".credentials-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if err := restrictToOwner(tmp); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return restrictToOwner(s.path)
}

func (s *fileStore) Get(profile string) (*Credential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.load()
	if err != nil {
		return nil, err
	}
	c, ok := all[profile]
	if !ok {
		return nil, ErrNotFound
	}
	return c, nil
}

func (s *fileStore) Set(profile string, c *Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.load()
	if err != nil {
		return err
	}
	all[profile] = c
	return s.save(all)
}

func (s *fileStore) Delete(profile string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.load()
	if err != nil {
		return err
	}
	delete(all, profile)
	if len(all) == 0 {
		err := os.Remove(s.path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return s.save(all)
}

// FilePath is where the fallback credential file lives.
func FilePath() (string, error) {
	dir, err := paths.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "credentials.json"), nil
}

// OpenStore returns the keychain when it works, else the file fallback. warn receives
// one line when the fallback is used. ICORE_CREDENTIAL_STORE=file|keychain forces a choice.
func OpenStore(warn func(string)) (Store, error) {
	fp, err := FilePath()
	if err != nil {
		return nil, err
	}
	file := &fileStore{path: fp}
	switch strings.ToLower(os.Getenv("ICORE_CREDENTIAL_STORE")) {
	case "file":
		return file, nil
	case "keychain", "keyring":
		return keyringStore{}, nil
	}
	if keychainWorks() {
		return keyringStore{}, nil
	}
	if warn != nil {
		hint := "install and unlock a Secret Service (e.g. gnome-keyring)"
		if runtime.GOOS != "linux" {
			hint = "check that the OS keychain is available"
		}
		warn(fmt.Sprintf("warning: the OS keychain is not available, so credentials are stored in %s (readable only by you). To use the keychain, %s.", fp, hint))
	}
	return file, nil
}

var (
	probeOnce sync.Once
	probeOK   bool
)

// keychainWorks writes, reads and deletes a probe item once per process.
func keychainWorks() bool {
	probeOnce.Do(func() {
		const item = "_probe"
		if err := keyring.Set(keyringService, item, "ok"); err != nil {
			return
		}
		v, err := keyring.Get(keyringService, item)
		_ = keyring.Delete(keyringService, item)
		probeOK = err == nil && v == "ok"
	})
	return probeOK
}
