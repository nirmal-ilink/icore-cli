# Changelog

All notable changes to icore are listed here. Versions follow [Semantic Versioning](https://semver.org).
While the major version is 0, minor releases may change commands and JSON fields; each such change is listed under **Breaking**.

## Unreleased

## v0.0.2

### Fixed
- `install.sh` failed on macOS with `ARCH: unbound variable`: the macOS shell treated a non-ASCII character after `$ARCH` as part of the name. Scripts and CLI messages are now plain ASCII.

## v0.0.1

First release of the installer and self-management commands. It does not talk to iCORE yet.

### Added
- `icore version` (with `--json`).
- `icore upgrade`: downloads a release, verifies its SHA-256 checksum, and replaces the binary in place. Supports `--version`, `--force` and `--dry-run`.
- `icore uninstall`: removes the binary, configuration and state. Supports `--keep-config`.
- Update notice on stderr, at most once a day. It is skipped in CI and turned off with `ICORE_NO_UPDATE_NOTIFIER=1`.
- Install scripts for macOS/Linux (`install.sh`) and Windows (`install.ps1`), with checksum verification and optional cosign signature verification.
- Release builds for macOS, Linux and Windows. Each release has a signed `checksums.txt`, SBOMs and build provenance.
