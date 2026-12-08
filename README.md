# icore

The command-line tool for **iCORE**, iLink's entity resolution platform.

Connect sources, run pipelines, review matches, read golden records, metrics and the audit log, from a terminal, a CI job or an AI agent. icore acts as you: iCORE's own role checks apply.

Releases are signed, every command has a stable `--json` contract and documented exit codes, and each release is tested end to end against a live iCORE ([verification report](docs/verification/REPORT.md)). See [CHANGELOG.md](CHANGELOG.md) for what's new.

## 60-second quickstart

```sh
# 1. Install (macOS, Linux; Windows: see Install below)
curl -fsSL https://icore.ilink-digital.com/install.sh | sh

# 2. Point it at your iCORE app and sign in (your browser opens)
icore init

# 3. Check everything is reachable, then look around
icore           # the interactive session: / for commands, Tab completes ids
icore doctor
icore run list --limit 5
icore review stats
```

## Documentation

| | |
|---|---|
| [Command reference](docs/reference.md) | Every command, flag, example and exit code, generated from the code |
| [CI and automation](docs/ci.md) | Service principals and ready-to-use GitHub Actions, GitLab and Azure Pipelines jobs |
| [AI agents](docs/mcp.md) | MCP server, client setup, Agent Skill |
| [JSON output](docs/json/README.md) | The schema of every command's `--json` output |
| [Versioning and deprecation](docs/versioning.md) | What may change and how you are warned |
| [Architecture](docs/architecture.md), [Contributing](CONTRIBUTING.md), [Security](SECURITY.md) | Working on icore |

## Install

The short URLs below redirect to the install scripts attached to the latest GitHub release (`https://github.com/nirmal-ilink/icore-cli/releases/latest/download/install.sh` and `install.ps1`), which you can also use directly.

**macOS and Linux**

```sh
curl -fsSL https://icore.ilink-digital.com/install.sh | sh
```

**Windows (PowerShell)**

```powershell
irm https://icore.ilink-digital.com/install.ps1 | iex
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
curl -fsSL https://icore.ilink-digital.com/install.sh | sh -s -- --version v0.0.1
```

```powershell
$env:ICORE_VERSION = 'v0.0.1'; irm https://icore.ilink-digital.com/install.ps1 | iex
```

## Verify a release

Every release publishes:
- `checksums.txt`, signed with [Sigstore](https://www.sigstore.dev) keyless signing in the release workflow (`checksums.txt.sigstore.json`)
- an SBOM per archive
- GitHub build provenance (SLSA)

`icore upgrade` always verifies the signature itself. The signer must be this repository's release workflow for a version tag, and the signature must be in the public Rekor transparency log. It refuses an unsigned or tampered release.

The install scripts check the archive's SHA-256 against `checksums.txt` every time. They also check the signature when `cosign` is on your PATH, or the GitHub build provenance when `gh` is installed and signed in; a failed or missing check is then an error, not a warning. With neither tool, the checksum and the archive come from the same place, so the one-line install trusts GitHub's TLS. For a first install on a machine that must not trust that alone, install `cosign` or `gh` first, or check by hand:

```sh
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/nirmal-ilink/icore-cli/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum -c checksums.txt --ignore-missing

gh attestation verify icore_<version>_linux_amd64.tar.gz --repo nirmal-ilink/icore-cli
```

## The interactive session

`icore` on its own opens a session that stays open, like a chat with your iCORE:

| Key | What it does |
|---|---|
| `/` | Every command in a menu, filtered as you type |
| Tab | Complete a command, flag, value or a real run, connector or entity id |
| `@` | Mention a run, connector or entity anywhere in a line |
| → | Take the greyed-out suggestion |
| ↑ ↓, Ctrl-R | Earlier commands, kept between sessions |
| `?` | Every shortcut |

`/use run <id>` pins a run so `run logs`, `run wait` and `pair list` get it, `/watch` rings when a run finishes, `/profile` and `/output` switch profile and format for the session. Each command runs exactly as it would on its own; Ctrl-C stops the command, Ctrl-D leaves. Details: `icore shell --help`.

## Commands

```
icore
├── init | doctor | version | upgrade | uninstall | completion <shell>
├── auth       login [--no-browser | --with-token] | status | token | logout
├── config     get | set | list | unset
├── connector  list | get | create -f <spec> | test | delete
├── run        start --connector <id> [--entity] [--wait] | list | get | wait | logs [--follow] | cancel
├── entity     list | get
├── golden     list --entity <id> | get | evidence
├── pair       list | get | verdict | resolve --decision <d> | undo
├── review     stats | bulk --decision <d> <filters> | bulk-undo <request-id>
├── metrics    [--metric <name>]
├── audit      list | export --file <path>
├── domain     list
├── mcp        serve [--allow-write] [--http] | tools | config <client> | install <client>
├── skill      install | show
└── schema     [command...] [--format json|llms|llms-full|markdown]
```

Every command has `--help` with examples (`icore <command> --help`). The full reference is [docs/reference.md](docs/reference.md).

**A typical session**

```sh
icore connector list --domain healthcare
icore connector test 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
icore run start --connector 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1 --entity 92237bcf-... --wait
icore pair list --run <run-id> --category possible --status pending
icore pair get CRM-0061::CRM-0062 --run <run-id>
icore pair resolve CRM-0061::CRM-0062 --decision confirmed --run <run-id>
icore golden list --entity 92237bcf-...
```

**Common flags**

| Flag | Meaning |
|---|---|
| `--json`, `-o table\|json\|yaml\|jsonl` | Output format. Tables go to a terminal; piped tables are tab-separated with a header. |
| `-q`, `--quiet` | Print only ids, one per line (lists). |
| `--limit N`, `--page P`, `--all` | Paging. `--all` fetches every page. |
| `--dry-run` | On every write: validate and print the exact request; nothing is sent. `review bulk --dry-run` asks iCORE for its real preview count. |
| `-y`, `--yes` | Skip confirmation. Destructive commands need it when there is no terminal. |
| `--domain` | Limit to domains (repeatable). |
| `--verbose` / `--debug` | `--verbose` logs one line per request to stderr (method, URL, status, time, request id). `--debug` adds headers and the shape of each body. Personal data is left out: search text, user filters, email addresses and record values are masked, and only ids, statuses, codes, timestamps and numbers are shown. Secrets and tokens are always removed. `ICORE_DEBUG_BODIES=full` logs whole bodies (still without secrets or emails) when you need them. |
| `--no-color` | No colour. Colour is only used on terminals; `NO_COLOR=1` and `TERM=dumb` also turn it off. |

More: `icore help output` (formats and the JSON contract), `icore help exit-codes`, `icore help environment`. Each command's JSON Schema is in [docs/json](docs/json/README.md).

**Safety rules for writes**

- **Secrets:**
  - `connector create` takes the secret from a no-echo prompt, `--secret-stdin` or `--secret-env NAME`.
  - A spec file that contains a secret is refused, and secrets are never accepted as flag values.
  - `connector get` and `connector list` never show a secret, not even masked.
- **Confirmation:** `connector delete`, `run cancel`, `review bulk` and `review bulk-undo` ask first. Without a terminal they exit 2 unless you pass `--yes`.
- **No blind retries:** `run start`, `connector create`, `pair resolve` and `review bulk` are never retried automatically, because iCORE has no idempotency keys. If a connection drops, the error says how to check what happened.
- **Bulk decisions:** `review bulk` previews, confirms, then applies only if the server count is unchanged. Otherwise it exits 5.

## AI agents

icore has an MCP server, an Agent Skill and a machine-readable command
reference. All three use your sign-in and iCORE role.

```sh
icore mcp install claude-code      # or claude-desktop, codex; read-only tools by default
icore skill install                # SKILL.md for Claude Code and ~/.agents/skills
icore schema                       # every command, flag and output schema as JSON
```

The MCP server starts read-only. `--allow-write` adds tools that start runs,
test connectors and record safe decisions. `--allow-destructive` adds tools
for bulk decisions, cancelling runs and rejected, merged or split decisions.
Each of those needs `confirm: true` and then your yes in the client's own
confirmation prompt; a client that cannot ask you cannot make them. Writes are
rate-limited, `--domain` is enforced on every object, and connector create and
delete are never offered. [docs/mcp.md](docs/mcp.md) covers the tools, the per-client
setup and the loopback HTTP transport. [llms.txt](llms.txt) and
[llms-full.txt](llms-full.txt) are generated from the command tree.

## Sign in

iCORE runs as a Databricks App, and it trusts the identity that Databricks puts on each
request. So `icore` signs you in to the **Databricks workspace** that hosts your iCORE app,
and sends that token only to the app.

| Situation | How |
|---|---|
| Your laptop | `icore auth login`: opens your browser (OAuth with PKCE, no secret involved) |
| SSH session, container, no browser | `icore auth login --no-browser`: open the printed link on any machine, sign in, then paste back the address your browser ends on |
| CI and automation | Set `ICORE_CLIENT_ID` and `ICORE_CLIENT_SECRET` for a Databricks **service principal** (see below) |
| One-off with an existing token | `... \| icore auth login --with-token` (stdin only; not renewed, so it stops at expiry). Personal access tokens (`dapi...`) are refused, because Databricks Apps don't accept them |

```sh
icore auth status   # who iCORE thinks you are, and your role
icore auth token    # a current access token for other tools (treat it as a secret)
icore auth logout   # removes the stored credential from this machine
```

Tokens are kept in the OS keychain: macOS Keychain, Windows Credential Manager, or Linux Secret Service. Without a keychain (headless Linux), icore warns you and uses `credentials.json` in its state directory. That file is readable only by you: `0600`, and an owner-only ACL on Windows. Access tokens renew automatically. A stored sign-in is tied to the app it was made for.

**Service principal for CI.** Full setup and pipeline examples are in [docs/ci.md](docs/ci.md). The service principal needs:
- the `workspace-access` entitlement
- **CAN USE** on the iCORE Databricks App
- an iCORE role (a `platform_users` row keyed by its application id, which is what Databricks forwards as its email)

```yaml
# GitHub Actions
env:
  ICORE_CLIENT_ID: ${{ vars.ICORE_CLIENT_ID }}
  ICORE_CLIENT_SECRET: ${{ secrets.ICORE_CLIENT_SECRET }}
  ICORE_APP_URL: https://icore-<workspace-id>.<n>.azure.databricksapps.com
  ICORE_HOST: https://adb-<workspace-id>.<n>.azuredatabricks.net
steps:
  - run: icore auth status --json
```

### Where icore sends credentials

These rules always apply, and no setting can relax them:
- Tokens go only to Databricks Apps hosts (`*.databricksapps.com`). For Azure apps, the app must also belong to the same workspace the token came from.
- Sign-in, refresh and service-principal secrets go only to Databricks workspace hosts over https. The OAuth endpoints must be on that same host, and redirects are never followed.
- A project `.icore.toml` (for example, one in a repository you cloned) may only pick one of *your* profiles and set `domains` and `output`. It can't set `app_url`, `host`, `client_id` or `ca_cert`.

## Profiles and configuration

```sh
icore init --profile staging --app-url https://icore-123.0.azure.databricksapps.com
icore --profile staging auth status
icore config list
icore config set output json
icore config get app_url --json   # shows the value and where it came from
```

Precedence, strongest first: **flags > `ICORE_*` environment variables > `.icore.toml` (project) > user config > defaults**.

| Setting | Flag | Environment | Notes |
|---|---|---|---|
| profile | `--profile`, `-p` | `ICORE_PROFILE` | default `default`; `config set default_profile` |
| app_url | `--app-url` | `ICORE_APP_URL` | the iCORE app |
| host | `--host` | `ICORE_HOST` | the Databricks workspace (found from an Azure app URL automatically) |
| domains | `--domain` (repeatable) | `ICORE_DOMAINS` | default domain scope |
| output | `--output`, `-o`, `--json` | `ICORE_OUTPUT` | `table`, `json`, `yaml`, `jsonl` |
| ca_cert | `--ca-cert` | `ICORE_CA_CERT` | extra CA certificates (corporate TLS inspection) |
| client_id | `auth login --client-id` | `ICORE_OAUTH_CLIENT_ID` | OAuth client for browser sign-in (default `databricks-cli`) |
| update_check | | `ICORE_NO_UPDATE_NOTIFIER=1` or `ICORE_TELEMETRY=0` | `config set update_check false` |

Files:
- **User config:** `~/.config/icore/config.toml` (`%APPDATA%\icore\config.toml` on Windows). It never holds secrets.
- **State** (update checks, the fallback credential file, refresh locks): `~/.local/state/icore` (`%LOCALAPPDATA%\icore`).

`HTTPS_PROXY` and `NO_PROXY` are honoured, and `--ca-cert` applies, for every connection icore makes: API calls, sign-in, release checks and upgrades. TLS verification can't be turned off.

### Privacy and telemetry

icore sends no telemetry: no usage data, no crash reports, no identifiers. It connects only to:

| Destination | When |
|---|---|
| Your iCORE app | Every command that reads or writes iCORE |
| Your Databricks workspace | Sign-in and token refresh |
| GitHub Releases (`github.com` and its download host) | The once-a-day release check (terminal only, never in CI), `icore doctor`, `icore upgrade` |
| The Sigstore trust root (`tuf-repo-cdn.sigstore.dev`) | `icore upgrade`, to verify the release signature |

`ICORE_TELEMETRY=0` turns off every call icore makes on its own (the release check and the one in `icore doctor`). A command you run still makes the calls its job needs.

## Troubleshooting

Run `icore doctor` first. It checks the configuration, the workspace (reachability and TLS), your clock, the credential and the iCORE API, and prints a fix for each failure.

| Message | Meaning |
|---|---|
| `the Databricks Apps proxy did not accept the token` | Not signed in, or the sign-in expired. Run `icore auth login`. A service principal needs `workspace-access` and CAN USE on the app. |
| `iCORE does not give this identity access` | Databricks accepted you, but you have no active iCORE role. Ask an iCORE Admin. |
| `the iCORE app is not running` | The Databricks App is stopped or starting. A workspace admin can start it under Compute > Apps. |
| `TLS certificate verification failed` | You're behind a TLS-inspecting proxy. Pass `--ca-cert` or set `ICORE_CA_CERT`. |
| `clock is off` | Sync your system clock. Tokens are rejected outside a few minutes. |

`--debug` logs every request and response to stderr: method, URL, status, timing and request id, plus headers and the shape of each body. Credential headers, tokens and secrets are redacted, and personal data is masked (see Common flags).

## Upgrade, check the version, uninstall

```sh
icore version          # or: icore version --json
icore upgrade          # latest release: Sigstore signature and checksum verified, replaced in place
icore upgrade --version v0.1.0
icore uninstall        # removes the binary, stored credentials, config and state; --keep-config keeps profiles
```

Homebrew installs upgrade with `brew upgrade --cask icore` and uninstall with `brew uninstall --cask icore`.

icore checks for a new release at most once a day and prints a one-line notice on stderr. It never checks in CI (`CI`, `GITHUB_ACTIONS` and similar variables) or when stderr is not a terminal. `icore doctor` also checks, unless you turn checks off. To turn them off, set `ICORE_NO_UPDATE_NOTIFIER=1` or `ICORE_TELEMETRY=0`, or run `icore config set update_check false`.

## Versioning

icore follows Semantic Versioning. Commands, flags, exit codes, `--json` fields and MCP tools are the public contract; a breaking change is announced as deprecated first, warned about on stderr, and removed no earlier than one minor release and 90 days later. Details: [docs/versioning.md](docs/versioning.md).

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
| 130 | Interrupted (Ctrl-C) |

`run wait` and `run start --wait` exit 0 only when the run succeeded; a failed or cancelled run exits 1. `connector test` exits 1 when the connection fails.

With `--json`, errors go to stderr as `{"error": {"code", "exit_code", "message", "hint", "retryable", "request_id"}}`.

## Building from source

```sh
go build ./cmd/icore
go test ./...
goreleaser release --snapshot --clean --skip=sign,sbom   # full cross-platform build into dist/
```

Tests, golden files, end-to-end tests and releases: [CONTRIBUTING.md](CONTRIBUTING.md). How the code is organised: [docs/architecture.md](docs/architecture.md).
