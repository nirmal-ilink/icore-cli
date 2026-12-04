# icore

The command-line tool for **iCORE**, iLink's entity resolution platform.

> **Status: v0.0.x, installer only.** These releases install, upgrade and uninstall the tool. Sign-in and the iCORE commands (connectors, pipeline runs, match review, golden records) come in the next releases. See [CHANGELOG.md](CHANGELOG.md).

## Install

Short URLs on `icore.ilink-digital.com` are coming; until then the scripts are served from the latest GitHub release.

**macOS and Linux**

```sh
curl -fsSL https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.sh | sh
```

**Windows (PowerShell)**

```powershell
irm https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.ps1 | iex
```

**Homebrew (macOS and Linux)**

```sh
brew tap nirmal-ilink/icore-cli https://github.com/nirmal-ilink/icore-cli
brew install --cask nirmal-ilink/icore-cli/icore
```

**Direct download:** pick the archive for your platform from [Releases](https://github.com/nirmal-ilink/icore-cli/releases), then check it against `checksums.txt`:

```sh
sha256sum -c checksums.txt --ignore-missing
```

| Platform | Archive |
|---|---|
| macOS, Apple silicon | `icore_<version>_darwin_arm64.tar.gz` |
| macOS, Intel | `icore_<version>_darwin_amd64.tar.gz` |
| Linux x64 | `icore_<version>_linux_amd64.tar.gz` |
| Linux arm64 | `icore_<version>_linux_arm64.tar.gz` |
| Windows x64 | `icore_<version>_windows_amd64.zip` |

The install scripts:
- work out your OS and CPU
- verify the archive's SHA-256 against the release's `checksums.txt` before installing anything
- install atomically
- never need `sudo` or admin rights

Where they install:
- **macOS and Linux:** `~/.local/bin/icore`. Change it with `--dir` or `ICORE_INSTALL_DIR`.
- **Windows:** `%LOCALAPPDATA%\Programs\icore\icore.exe`, which is also added to your user PATH.

**Pin a version**

```sh
curl -fsSL https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.sh | sh -s -- --version v0.0.1
```

```powershell
$env:ICORE_VERSION = 'v0.0.1'; irm https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.ps1 | iex
```

## Verify a release

Every release publishes:
- `checksums.txt`, signed with [Sigstore](https://www.sigstore.dev) keyless signing in the release workflow (`checksums.txt.sigstore.json`)
- an SBOM per archive
- GitHub build provenance (SLSA)

When `cosign` is on your PATH, the install scripts check the signature too. To check by hand:

```sh
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/nirmal-ilink/icore-cli/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum -c checksums.txt --ignore-missing

gh attestation verify icore_<version>_linux_amd64.tar.gz --repo nirmal-ilink/icore-cli
```

## Upgrade, check the version, uninstall

```sh
icore version          # or: icore version --json
icore upgrade          # latest release, checksum verified, replaced in place
icore upgrade --version v0.0.1
icore uninstall        # removes the binary, config and state; --keep-config keeps profiles
```

Homebrew installs upgrade with `brew upgrade --cask icore` and uninstall with `brew uninstall --cask icore`.

icore checks for a new release at most once a day and prints a one-line notice on stderr. It never checks in CI (`CI`, `GITHUB_ACTIONS` and similar variables) or when stderr is not a terminal. To turn it off, set `ICORE_NO_UPDATE_NOTIFIER=1`.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | General error |
| 2 | Usage error: bad flag, argument or input, or confirmation needed (add `--yes`) |
| 3 | Authentication or permission error |
| 4 | Not found |
| 5 | Conflict |
| 6 | Rate limited or temporarily unavailable; safe to retry |
| 7 | Network or TLS error |

With `--json`, errors go to stderr as `{"error": {"code", "exit_code", "message", "hint", "retryable", "request_id"}}`.

## Building from source

```sh
go build ./cmd/icore
go test ./...
goreleaser release --snapshot --clean --skip=sign,sbom   # full cross-platform build into dist/
```
