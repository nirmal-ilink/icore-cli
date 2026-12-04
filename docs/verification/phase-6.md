# Phase 6 verification: security and privacy

Date: 2026-12-04. Build: `main` after v0.4.0, to be released as v0.5.0. The local runs used the same code.

## Requirements and evidence

| Requirement | How it is met | Evidence |
|---|---|---|
| Validate every input; never pass user input to a shell | Flags, ids, config files, spec files, MCP arguments, release versions and server responses are all validated (see the review checklist below). The three `exec` uses run fixed programs with argv: the browser opener with an https URL on the workspace host, `claude` for `mcp install`, and `cmd.exe` on Windows uninstall over this executable's own path, which refuses `"%^`. None goes through a shell. The install scripts quote every variable and validate the version before use. Interactive input lines are capped at 4096 characters. | Review checklist item 1. gosec G204 is clean, with every exception justified in the code. |
| TLS verification always on | No `InsecureSkipVerify` anywhere. TLS 1.2+. Plain http only for loopback addresses (local development and test mirrors). Redirects are not followed for API and OAuth calls. Release downloads follow https redirects only. | `TestCorporateNetwork`: a private-CA certificate is refused without `--ca-cert`. `TestDownloaderRefusesPlainHTTPRedirectsAndOversizeEntries`. |
| Custom CA (`--ca-cert`, `ICORE_CA_CERT`) and HTTPS_PROXY | Every HTTP client goes through one constructor: system roots plus the extra PEM, and `ProxyFromEnvironment`. That covers API calls, sign-in, the release check, upgrade downloads and (new) the Sigstore trust-root fetch. | `TestCorporateNetwork` (in a child process, so the proxy settings apply from the first request): the private CA is accepted through a CONNECT proxy, and `NO_PROXY` is honoured. Live: `auth status` through a local CONNECT proxy signed in as Admin; the proxy logged `CONNECT icore-7405615067070380.0.azure.databricksapps.com:443`. |
| No tokens, secrets or personal data in debug logs | `--debug` now logs each body's shape, not its values. Ids, statuses, codes, timestamps and numbers stay; strings become `<string N>`. Email addresses are removed from all log text. Query values for search text and people are masked. Credentials in URLs (`scheme://user:pass@`) are removed. `ICORE_DEBUG_BODIES=full` is an explicit opt-in for whole bodies, with a stderr note, and still removes secrets and emails. | `TestDebugHidesPersonalData`, `TestShapeKeepsOnlyNonPersonalValues`, `TestURLMasksSearchAndPeople`, `TestTextRemovesURLCredentials`, plus the Phase 4 credential tests. Live: in a `--debug` log of `pair list --search Clinic` and `auth status` (32 lines), the access token, the user's email, the search text and the record name each appeared 0 times. |
| Telemetry opt-in, documented, off with `ICORE_TELEMETRY=0` | icore ships no telemetry. `ICORE_TELEMETRY=0` (or `false`/`off`/`no`) also turns off the only call icore makes on its own: the release check, including the one in `icore doctor`. Every outbound destination is listed in `icore help environment` and in the README "Privacy and telemetry" section. | `TestTelemetryOffStopsTheReleaseCheck`. Live: `ICORE_TELEMETRY=0 icore doctor` reports `dev (release check off)`. |
| Dependency audit and secret scan in CI | Every push and PR runs govulncheck, `go mod verify`, gosec, staticcheck and gitleaks over the full history. New: a weekly scheduled run, so a new advisory is found without a code change. New on PRs: dependency review (fails on moderate+ vulnerabilities and licences outside the allow list). New: release tags run the same gates and must be on `main`. | `.github/workflows/ci.yml`, `.github/workflows/release.yml`. Run locally: govulncheck "No vulnerabilities found", gitleaks "no leaks found", `go mod verify` "all modules verified". |

## Independent security review

An independent reviewer read the whole repository: code, install scripts, workflows and docs. It found no critical or high issues, and no disabled TLS, shell use or telemetry. Every finding was addressed:

| # | Finding | Fix |
|---|---|---|
| M1 | Without `cosign`, the one-line install checks only a same-origin checksum | The installers now also verify GitHub build provenance (`gh attestation verify`) when `gh` is signed in; a failed check stops the install. The README states the trust model and how to verify a first install. Live: `install.ps1` printed "Provenance verified (gh attestation, Sigstore)" for v0.3.0. |
| M2 | Release tags were gated only by vet and tests | The release workflow requires the tagged commit to be on `main` and runs `go mod verify`, gosec, govulncheck and gitleaks before the signing job (which also needs your approval). |
| 3 | `install.sh` loopback-http check was a prefix match | Exact host match (`127.0.0.1` or `localhost`, then `:`, `/` or end). |
| 4 | Stale-lock theft could let two refreshes run | The refresh lock is now an OS file lock (flock / LockFileEx), released by the OS if the process dies and only by its holder. `TestRefreshLockIsExclusiveAcrossProcesses` uses two real processes. |
| 5 | CSV formula injection in `audit export` | Cells starting with `= + - @`, tab or CR are prefixed with `'` (`TestAuditCSVFormulasAreNeutralised`). |
| 6 | C1 control characters in `--json`/jsonl; raw server ids in some messages | JSON output escapes U+0080-U+009F (`TestJSONOutputEscapesC1Controls`); ids go through `oneLine`. |
| 7 | README contradicted the code | `--debug`, telemetry, the release check and the installer trust model are corrected. |
| 8 | MCP audit and domain tools ignored `--domain` | A scoped server refuses `icore_search_audit` and lists only its own domains (`TestMCPScopedServerHidesOtherDomains`). |
| 9 | Env tokens had no workspace check without `ICORE_HOST` | For an Azure app URL, the workspace is derived without a network call and the same-workspace check applies (`TestDeriveHostNeedsNoNetwork`). AWS and GCP app URLs do not name a workspace the host can be matched to: that limit is documented, and the Databricks Apps proxy rejects tokens from another workspace. |
| 10 | Release downloader followed any redirect and truncated oversize entries | https-only redirects; an oversize entry is an error. |
| 11 | Fixed temp names for config and update-check files | `CreateTemp` plus fsync and rename. A lost write error the change itself introduced was caught by staticcheck and fixed. |
| 12 | MCP confirmations could be replayed | The request state carries a nonce and a 5-minute expiry, and is spent on first use (`TestMCPConfirmationIsBoundToTheCall`). |
| 13 | A project `.icore.toml` could pick a profile silently | `Using profile "<name>" from <file>` is printed on stderr (`TestProjectProfileIsAnnounced`). MCP still ignores project files. |
| 14 | Personal data in `--debug` | See the requirement above. |
| 15 | MCP HTTP bearer token printed to stderr | The token is written to an owner-only file in the state folder and removed when the server stops. |
| 18 | A cut-short `curl \| sh` could run half a script | The whole script runs from `main`, called on its last line (`install.ps1` already ran in one block). |
| 20 | CI secret visible to setup steps | `ICORE_CLIENT_SECRET` is set only on the two steps that run icore. |
| 21 | Input line length; large debug bodies | `readLine` is capped; bodies over 1 MiB are measured, not parsed. |

Accepted, with reasons:

- **16 (an agent with a shell can run `icore auth token` or `--yes`):** a CLI cannot tell an agent from a script. The Agent Skill forbids both, and agents that need guard rails should use the MCP server, where destructive calls need a human yes.
- **17 (`all-apis offline_access` scope):** the Databricks Apps proxy needs a workspace OAuth token, and Databricks has no narrower scope that the proxy accepts. Recorded for review if Databricks adds one.
- **19 (the Homebrew cask removes quarantine):** the binary is not notarised. The cask pins the archive's SHA-256, and `icore upgrade` verifies Sigstore signatures. Apple notarisation stays an open item that needs a Developer ID certificate.

## Live end-to-end (built binary, live iCORE, eval data)

These tests all **pass** against the live app on the Phase 6 build (251 s; eval data; all writes undone or cleaned up): `TestIdentity`, `TestReadCommands`, `TestConnectorTestOnEvalConnector`, `TestConnectorCreateTestDelete`, `TestPairResolveAndUndo`, `TestReviewBulkApplyAndUndo`, `TestRunStartAndCancel`, `TestMCPStdioReadTools`, `TestMCPStdioResolveAndUndoOnEval`, `TestMCPStdioConnectorTestOnEval`, `TestMCPHTTPLoopback` and `TestMCPStdioDestructiveNeedsHuman`. `TestRunFullSmokeWithWait` (24 min) was not rerun: pipeline code is unchanged since its Phase 3 pass.

Also passing: unit tests on Windows; `go vet` for Windows, Linux and macOS; staticcheck, including the e2e package; and gosec, govulncheck, gitleaks and `go mod verify`.
