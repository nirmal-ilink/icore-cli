# Versioning and deprecation

icore follows [Semantic Versioning](https://semver.org): `vMAJOR.MINOR.PATCH`. Every release is listed in the [changelog](../CHANGELOG.md), signed with Sigstore, and installable by exact version (`install.sh --version vX.Y.Z`, `icore upgrade --version vX.Y.Z`).

## What the contract covers

These are icore's public interface. Scripts, CI jobs and AI agents depend on them:

| Surface | Defined in |
|---|---|
| Command names and their arguments | [reference.md](reference.md), `icore schema` |
| Flag names, types and defaults | the same |
| Exit codes and their meaning | [reference.md#exit-codes](reference.md#exit-codes), `icore help exit-codes` |
| `--json`, `yaml` and `jsonl` output: field names, types and nesting | [docs/json](json/README.md) (one JSON Schema per command, generated from the code) |
| The JSON error object on stderr | [error.schema.json](json/error.schema.json) |
| Environment variables and config keys | `icore help environment`, `icore config list` |
| MCP tool names, input schemas and output schemas | `icore mcp tools --json`, [mcp.md](mcp.md) |

Not covered: human-readable table output, help wording, hints, colours, and the text of error messages (match on `code` and `exit_code`, not on `message`).

## What each version number means

| Change | Release |
|---|---|
| Bug fix, security fix, documentation | patch: `v1.4.2` to `v1.4.3` |
| New command, flag, JSON field, exit-code use, MCP tool or optional tool argument | minor: `v1.4.3` to `v1.5.0` |
| Removing or renaming any of the above, changing a field's type or meaning, changing what an exit code means, making an optional input required | major: `v1.5.0` to `v2.0.0` |

While the major version is **0** (today), a minor release may also contain breaking changes. Each one is listed under **Breaking** in the changelog, with what to change, and none ships without a deprecation step first unless it fixes a security problem or a contract bug that made the old behaviour wrong. One example is `review stats` keys moving from `noMatch` to `no_match` in v0.6.0 to match the snake_case contract.

JSON readers should ignore fields they don't know: adding a field is never a breaking change.

## Deprecation policy

A command, flag, JSON field, environment variable or MCP tool is removed only after it has been deprecated:

1. **Announce.** The changelog lists it under **Deprecated**, with the replacement and the earliest version that may remove it.
2. **Warn.** Using a deprecated command or flag prints a warning on stderr that names the replacement. The warning never goes to stdout, so `--json` output stays clean. A deprecated JSON field keeps its value and is marked `deprecated` in its JSON Schema.
3. **Wait.** It keeps working for at least **one minor release and 90 days**, whichever is longer. After v1.0.0 it stays until the next major release.
4. **Remove.** It is removed in a release whose changelog lists it under **Breaking**.

Security fixes are the only exception: something unsafe may be disabled at once, and the changelog says why.

## Supported versions

Security fixes go to the latest minor release. `icore upgrade` always offers the latest signed release, and refuses to downgrade unless you pass `--allow-downgrade`, because older releases can lack security fixes. Pin a version in CI (see [ci.md](ci.md)) and read the changelog before you bump it.

## How releases are made

- **Gates:** a release tag must point to a commit on `main` that passes the unit tests on Linux, macOS and Windows, staticcheck, gosec, govulncheck, `go mod verify` and gitleaks.
- **Approval:** the release job needs a maintainer's approval before it signs and publishes anything.
- **Artifacts:** each release publishes archives for macOS and Linux (x64 and arm64) and Windows (x64; Windows on Arm runs it under emulation), plus SHA-256 checksums signed with Sigstore keyless signing, an SBOM per archive, GitHub build provenance and a Homebrew cask.
- **After publishing:** the install tests rerun every install route on clean runners.
