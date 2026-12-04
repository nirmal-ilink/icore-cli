package release

import (
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"github.com/theupdateframework/go-tuf/v2/metadata/fetcher"

	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
)

// The only identity allowed to sign releases: this repository's release workflow,
// run for a version tag, with a GitHub Actions OIDC token.
const (
	signerIssuer   = "https://token.actions.githubusercontent.com"
	signerSANRegex = `^https://github\.com/` + buildinfo.Repository + `/\.github/workflows/release\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`
)

// SignatureVerifier checks checksums.txt against its Sigstore bundle.
type SignatureVerifier func(checksums, bundleJSON []byte) error

// SigstoreVerifier verifies with the public-good Sigstore trust root, fetched and
// cached through TUF (the root of trust is embedded in sigstore-go). It requires a
// Fulcio certificate for the release workflow identity, an entry in the Rekor
// transparency log, and a signed certificate timestamp.
//
// hc (nil = a default client) fetches the trust root, so a corporate proxy and extra
// CA certificates apply to it as to every other request.
func SigstoreVerifier(cacheDir string, hc *http.Client) SignatureVerifier {
	return func(checksums, bundleJSON []byte) error {
		var b bundle.Bundle
		if err := b.UnmarshalJSON(bundleJSON); err != nil {
			return fmt.Errorf("reading the signature bundle: %w", err)
		}
		opts := tuf.DefaultOptions()
		if hc != nil {
			f := fetcher.NewDefaultFetcher()
			f.SetHTTPClient(hc)
			f.SetHTTPUserAgent("icore-cli/" + buildinfo.Version)
			opts.WithFetcher(f)
		}
		if cacheDir != "" {
			opts.CachePath = filepath.Join(cacheDir, "sigstore-tuf")
		}
		trusted, err := root.FetchTrustedRootWithOptions(opts)
		if err != nil {
			return fmt.Errorf("loading the Sigstore trust root: %w", err)
		}
		v, err := verify.NewVerifier(trusted,
			verify.WithSignedCertificateTimestamps(1),
			verify.WithTransparencyLog(1),
			verify.WithObserverTimestamps(1))
		if err != nil {
			return err
		}
		id, err := verify.NewShortCertificateIdentity(signerIssuer, "", "", signerSANRegex)
		if err != nil {
			return err
		}
		if _, err := v.Verify(&b, verify.NewPolicy(verify.WithArtifact(bytes.NewReader(checksums)), verify.WithCertificateIdentity(id))); err != nil {
			return fmt.Errorf("signature check failed: %w", err)
		}
		return nil
	}
}
