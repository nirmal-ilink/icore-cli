// Package release finds, downloads and verifies icore release archives.
//
// Releases are GitHub Releases laid out as:
//
//	<base>/latest                       → 302 to <base>/tag/vX.Y.Z
//	<base>/download/vX.Y.Z/checksums.txt
//	<base>/download/vX.Y.Z/icore_X.Y.Z_<os>_<arch>.tar.gz   (.zip on Windows)
//
// The install scripts use the same layout, so a mirror (ICORE_RELEASES_URL) only
// has to reproduce it.
package release

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
)

// DefaultBase is where official releases are published.
const DefaultBase = "https://github.com/" + buildinfo.Repository + "/releases"

// MaxArchiveBytes bounds downloads; a release archive is about 6 MB.
const MaxArchiveBytes = 200 << 20

// Base returns the release base URL, honouring ICORE_RELEASES_URL (a mirror of the
// GitHub Releases layout). A mirror must use https, except on a loopback address.
func Base() (string, error) {
	b := strings.TrimRight(os.Getenv("ICORE_RELEASES_URL"), "/")
	if b == "" {
		return DefaultBase, nil
	}
	u, err := url.Parse(b)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("ICORE_RELEASES_URL %q is not a URL", b)
	}
	h := u.Hostname()
	if u.Scheme != "https" && !(u.Scheme == "http" && (h == "127.0.0.1" || h == "localhost" || h == "::1")) {
		return "", fmt.Errorf("ICORE_RELEASES_URL must use https")
	}
	return b, nil
}

// Client downloads release metadata and assets.
type Client struct {
	Base string
	HTTP *http.Client
	// UserAgent is sent on every request.
	UserAgent string
	// Verify checks checksums.txt against its signature bundle. Download refuses to
	// proceed without one.
	Verify SignatureVerifier
	// err is a configuration error (bad ICORE_RELEASES_URL) reported on first use.
	err error
}

// NewClient returns a client for Base() with Sigstore verification. cacheDir holds
// the Sigstore trust-root cache ("" = sigstore default). hc should be the CLI's HTTP
// client (TLS verification, extra CA certificates, HTTPS_PROXY); nil uses a default
// one with a 5-minute timeout.
func NewClient(cacheDir string, hc *http.Client) *Client {
	base, err := Base()
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Client{
		Base:      base,
		HTTP:      hc,
		UserAgent: "icore-cli/" + buildinfo.Version,
		Verify:    SigstoreVerifier(cacheDir, hc),
		err:       err,
	}
}

// NormalizeVersion turns "1.2.3" or "v1.2.3" into "v1.2.3" and rejects anything else.
func NormalizeVersion(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("empty version")
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	// Canonical rejects the "v1" / "v1.2" shorthands and build metadata, which releases never use.
	if !semver.IsValid(v) || semver.Canonical(v) != v {
		return "", fmt.Errorf("%q is not a semantic version (expected vMAJOR.MINOR.PATCH)", v)
	}
	return v, nil
}

// Newer reports whether candidate is a newer version than current. A "dev" build is
// never considered older than a release, so development binaries are not nagged.
func Newer(candidate, current string) bool {
	c, err := NormalizeVersion(candidate)
	if err != nil {
		return false
	}
	cur, err := NormalizeVersion(current)
	if err != nil {
		return false
	}
	return semver.Compare(c, cur) > 0
}

// Latest returns the tag of the newest published (non-prerelease) release by reading the
// redirect of <base>/latest. It does not use the GitHub API, so it is not rate limited.
func (c *Client) Latest(ctx context.Context) (string, error) {
	if c.err != nil {
		return "", c.err
	}
	hc := *c.HTTP
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.Base+"/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 300 || res.StatusCode > 399 {
		return "", fmt.Errorf("looking up the latest release: %s returned %s (no release published yet?)", c.Base+"/latest", res.Status)
	}
	loc := res.Header.Get("Location")
	tag := path.Base(strings.TrimRight(loc, "/"))
	v, err := NormalizeVersion(tag)
	if err != nil {
		return "", fmt.Errorf("unexpected latest-release redirect %q: %w", loc, err)
	}
	return v, nil
}

// AssetName returns the archive name GoReleaser produces for a platform.
func AssetName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("icore_%s_%s_%s%s", strings.TrimPrefix(version, "v"), goos, goarch, ext)
}

func (c *Client) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	hc := *c.HTTP
	hc.CheckRedirect = httpsRedirectsOnly
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: GET %s: %s", ErrNotFound, url, res.Status)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("GET %s: response larger than %d bytes", url, limit)
	}
	return body, nil
}

// ExpectedChecksum finds the SHA-256 for asset in a checksums.txt body.
func ExpectedChecksum(checksums []byte, asset string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(checksums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset {
			sum := strings.ToLower(fields[0])
			if len(sum) != 64 {
				return "", fmt.Errorf("malformed checksum for %s", asset)
			}
			if _, err := hex.DecodeString(sum); err != nil {
				return "", fmt.Errorf("malformed checksum for %s", asset)
			}
			return sum, nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s", asset)
}

// Download fetches the archive for a platform and verifies it: the signature on
// checksums.txt first (release workflow identity, Sigstore), then the archive's
// SHA-256 against it. The bytes are only returned after both checks pass.
func (c *Client) Download(ctx context.Context, version, goos, goarch string) (archive []byte, asset string, err error) {
	if c.err != nil {
		return nil, "", c.err
	}
	asset = AssetName(version, goos, goarch)
	dir := c.Base + "/download/" + version + "/"
	sums, err := c.get(ctx, dir+"checksums.txt", 1<<20)
	if err != nil {
		return nil, asset, err
	}
	if c.Verify == nil {
		return nil, asset, errors.New("no signature verifier configured")
	}
	sig, err := c.get(ctx, dir+"checksums.txt.sigstore.json", 1<<20)
	if err != nil {
		return nil, asset, fmt.Errorf("the release has no signature bundle (%v); refusing to install an unsigned release", err)
	}
	if err := c.Verify(sums, sig); err != nil {
		return nil, asset, fmt.Errorf("%s: %w; nothing was installed", version, err)
	}
	want, err := ExpectedChecksum(sums, asset)
	if err != nil {
		return nil, asset, err
	}
	archive, err = c.get(ctx, dir+asset, MaxArchiveBytes)
	if err != nil {
		return nil, asset, err
	}
	got := sha256.Sum256(archive)
	if hex.EncodeToString(got[:]) != want {
		return nil, asset, fmt.Errorf("checksum mismatch for %s: expected %s, got %s; the download was not installed", asset, want, hex.EncodeToString(got[:]))
	}
	return archive, asset, nil
}

// ExtractBinary returns the icore executable from a release archive.
func ExtractBinary(archive []byte, asset string) ([]byte, error) {
	name := "icore"
	if strings.HasSuffix(asset, ".zip") {
		name = "icore.exe"
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", asset, err)
		}
		for _, f := range zr.File {
			if path.Base(f.Name) == name && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return readAllMax(rc, MaxArchiveBytes)
			}
		}
		return nil, fmt.Errorf("%s does not contain %s", asset, name)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", asset, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s does not contain %s", asset, name)
		}
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", asset, err)
		}
		if h.Typeflag == tar.TypeReg && path.Base(h.Name) == name {
			return readAllMax(tr, MaxArchiveBytes)
		}
	}
}

// httpsRedirectsOnly follows at most 10 redirects, and only to https (or to a loopback
// http mirror used in tests).
func httpsRedirectsOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	h := req.URL.Hostname()
	if req.URL.Scheme != "https" && !(req.URL.Scheme == "http" && (h == "127.0.0.1" || h == "localhost" || h == "::1")) {
		return fmt.Errorf("refusing a redirect to %s://%s", req.URL.Scheme, req.URL.Host)
	}
	return nil
}

// readAllMax reads r, failing (not truncating) when it holds more than max bytes.
func readAllMax(r io.Reader, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("archive entry larger than %d bytes", max)
	}
	return b, nil
}

// ErrNotFound means the release or one of its files does not exist.
var ErrNotFound = errors.New("not found")
