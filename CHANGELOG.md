# Changelog

All notable changes to icore are listed here. Versions follow [Semantic Versioning](https://semver.org).
While the major version is 0, minor releases may change commands and JSON fields; each such change is listed under **Breaking**.

## Unreleased

## v0.5.0

Security and privacy.

### Added
- `ICORE_TELEMETRY=0` turns off every call icore makes on its own (the release check, also in `icore doctor`). icore sends no telemetry; every outbound destination is listed in `icore help environment` and the README.
- `ICORE_DEBUG_BODIES=full` for whole bodies in `--debug` output (secrets and emails still removed).
- The install scripts verify GitHub build provenance with `gh attestation verify` when `gh` is installed and signed in.

### Changed
- `--debug` no longer shows personal data. Bodies are logged as their shape (ids, statuses, codes, timestamps and numbers are kept), email addresses are removed, search and user filters are masked, and credentials in URLs are removed.
- `--ca-cert` and `HTTPS_PROXY` now also apply to release checks, upgrades and the Sigstore trust-root fetch.
- `audit export` prefixes spreadsheet-formula cells with `'`.
- `--json` and jsonl output escape C1 control characters.
- Token refreshes are serialised with an OS file lock.
- `icore mcp serve --http` writes its bearer token to an owner-only file instead of stderr.
- MCP: confirmations are single-use and expire after 5 minutes; a `--domain`-scoped server does not offer the audit log.
- A `.icore.toml` that picks the profile is announced on stderr.
- Release tags must be on `main` and pass the security gates; CI adds a weekly vulnerability scan, `go mod verify` and dependency review on pull requests.

## v0.4.0

AI agents.

### Added
- `icore mcp serve`: an MCP server on stdio, or on streamable HTTP over loopback only with a bearer token (`--http 127.0.0.1:<port>`). It has 25 curated tools with strict input schemas and the same output schemas as `--json`. Read-only by default; `--allow-write` and `--allow-destructive` add tiers. Destructive calls need `confirm: true` and the user's yes in the client's confirmation prompt (elicitation). Writes are limited per 10 minutes (`--write-limit`). `--domain` is enforced on id-addressed calls, a project's `.icore.toml` is ignored, and results are cleaned of invisible characters and token-shaped strings and capped at 512 KiB.
- `icore mcp tools`, `icore mcp config <client>` (copy-paste snippets) and `icore mcp install claude-code|claude-desktop|codex`. Install keeps your other servers, backs files up first, and replaces an existing entry only with `--force`.
- An Agent Skill (`skills/icore/SKILL.md`, agentskills.io format), with `icore skill install` and `icore skill show`.
- `icore schema`: every command, flag, example, exit code, environment variable, output schema and MCP tool as JSON. `--format llms|llms-full` renders `llms.txt` and `llms-full.txt`, which ship in each release archive.

## v0.3.0

Output, errors and the JSON contract.

### Added
- A JSON Schema for every command's `--json` output, generated from the code ([docs/json](docs/json/README.md)), and golden tests that pin the output.
- `icore help output`, `icore help exit-codes` and `icore help environment`.
- `--all` with `-o jsonl` or `-q` streams page by page in constant memory.
- `--limit`, `--page` and `--all` on `connector list` and `entity list` too.
- Colour for status values and error prefixes on terminals. It honours `--no-color`, `NO_COLOR` and `TERM=dumb`, and on Windows is used only where the console supports it.
- `--debug` logs headers and bodies, with secrets and tokens redacted and bodies truncated. `--verbose` stays one line per request.

### Changed
- All timestamps are ISO-8601 UTC with milliseconds, including values iCORE returns in other forms. `auth status`/`auth token` `expires_at` gained milliseconds.
- `auth logout`, `auth token`, `connector create/delete`, `audit export` and `review bulk-undo` JSON now come from named result types. Field names are unchanged.

## v0.2.0

The core iCORE workflow.

### Added
- `connector list/get/create/test/delete`. Specs are YAML or JSON; secrets come only from a prompt, stdin or an environment variable.
- `run start/list/get/wait/logs/cancel`, with `--wait`, `--timeout` and `logs --follow` (JSON Lines when piped with `-o jsonl`).
- `entity list/get` and `golden list/get/evidence`.
- `pair list/get/verdict/resolve/undo` and `review stats/bulk/bulk-undo`. Bulk uses iCORE's server-side preview and its expected-count check.
- `metrics`, `audit list/export` and `domain list`.
- Global `-q/--quiet`, `-v/--verbose`, `--limit/--page/--all`; `--dry-run` on every write; typo suggestions; shell completion.
- Every command's JSON uses a stable `snake_case` contract with ISO-8601 timestamps and numeric durations.

## v0.1.0

Sign-in, profiles, configuration and diagnostics, with a security review of all of it.

### Added
- `icore init`: guided setup (app URL, workspace, sign-in, default domains). Every prompt also has a flag.
- `icore auth login`: browser sign-in (OAuth with PKCE), `--no-browser` paste-back for SSH, and `--with-token` from stdin. Plus `auth status`, `auth logout` and `auth token`.
- Service-principal sign-in for CI through `ICORE_CLIENT_ID` and `ICORE_CLIENT_SECRET`.
- Tokens stored in the OS keychain, falling back to an owner-only file. Automatic renewal, with a lock so parallel icore processes don't clash.
- Named profiles; `icore config get/set/list/unset`; settings precedence of flags > env > `.icore.toml` > user config > defaults.
- `icore doctor`: configuration, workspace and TLS, clock, credential, iCORE API and version checks, each with a fix.
- Global flags `--profile`, `--app-url`, `--host`, `--output` (table/json/yaml/jsonl), `--ca-cert`, `--domain` and `--debug`.
- Exit code 130 on Ctrl-C.

### Security
- `icore upgrade` verifies the release's Sigstore signature in-process before checking the checksum. It is https only and refuses downgrades without `--allow-downgrade`.
- Tokens are sent only to Databricks Apps of the same workspace. Sign-in goes only to Databricks workspace hosts, OAuth endpoints must be same-origin, and redirects are never followed.
- A project `.icore.toml` can't change where credentials go (`app_url`, `host`, `client_id`, `ca_cert`).
- The loopback sign-in listener ignores forged callbacks. Server text has control characters stripped before it reaches your terminal.
- `uninstall` removes stored credentials and deletes only icore's own files.
- Install scripts: https only, the signature is required when cosign is present, Windows PATH keeps its registry type, and a failed swap rolls back.
- CI: actions pinned by commit, tools pinned, staticcheck and gosec added, signing isolated from tests, releases need maintainer approval, and `v*` tags are restricted.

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
