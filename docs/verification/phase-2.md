# Phase 2 verification: setup, sign-in, configuration and security

Date: 2026-12-04. Build under test: `main` at the v0.1.0 tag (local runs used the same code as `0.1.0-rc.2`).

**Live environment:**
- iCORE app `https://icore-7405615067070380.0.azure.databricksapps.com`, workspace `adb-7405615067070380`, through the real Databricks Apps proxy
- deployment `01f1efec3a7f18c589d62a85aec99a6c` (iCORE `dev` @ ce58c72 with `GET /api/me` and `x-request-id`)

## Server change in iCORE (ER-Accelerator `dev`: 6593873, bc2fcf7, ce58c72)

| Item | Test | Result | Evidence |
|---|---|---|---|
| `GET /api/me` (identity, role, pages, flags, app version) | route tests (5) plus live | Pass | Live through the proxy: `{"apiVersion":1,"email":"nirmalkumar…","role":"Admin",…}` |
| `x-request-id`: kept when well-formed, minted otherwise, never echoed when malformed | middleware tests (4) plus live | Pass | Production-mode smoke: `x-request-id: cli-smoke-12345678` echoed. Live: the proxy supplies its own id, which iCORE echoes |
| No identity, unknown user, forged `x-databricks-user-*` or `x-forwarded-groups` | production-mode smoke test | Pass | all `401 {"error":"Unauthorized"}` |
| Regression | full suite | Pass | 3,425 passed. The only 32 failures are the known Node 26 localStorage store tests, which fail on the previous release too |
| Build trace root pinned (a stray `package-lock.json` in a parent folder nested the standalone output) | contract test plus build | Pass | `.next/standalone/server.js` present; middleware manifest non-empty; no `dapi` token in the build; 475 Academy files |

## CLI: live against the real iCORE app

| Command or feature | Result | Evidence (trimmed) |
|---|---|---|
| `icore init --app-url … --no-login --yes` | Pass | workspace derived from the app URL: `https://adb-7405615067070380.0.azuredatabricks.net` |
| `icore auth login` (browser, PKCE) | Pass | `Signed in to iCORE as nirmalkumar.pukazhenthi@embedash.onmicrosoft.com (Admin)`, `Credential stored in the keychain` |
| `icore auth login --no-browser` (port 8020 blocked, as on a remote host; URL pasted by the user) | Pass | `Signed in to iCORE as … (Admin), profile "paste"` |
| `icore auth login --with-token` (stdin) | Pass | profile `pasted`, `refreshable=false` |
| `--with-token` with a personal access token | Pass (refused) | exit 2, `Databricks Apps (and so iCORE) accept only OAuth tokens` |
| `ICORE_TOKEN` | Pass | `method: env-token, role: Admin` |
| Invalid token | Pass (refused) | exit 3, request id `af7cc468-…` |
| Service principal (`ICORE_CLIENT_ID` / `ICORE_CLIENT_SECRET`) | Pass, locally and in CI | `Signed in as 74872051-… (icore-cli-ci (service principal))`, `Role Developer`. The GitHub `live-auth` job passes on a clean runner |
| Automatic refresh of an expired access token | Pass | new token hash and expiry saved; then `200` |
| `icore auth status` / `--json` / `-o yaml` | Pass | role, workspace, credential, expiry |
| `icore auth token` / `--json` | Pass | 1,004-byte token; JSON keys `access_token`, `expires_at` |
| `icore auth logout` | Pass | then `status` exits 3 |
| `icore doctor` | Pass | all checks OK, plus a real clock warning: this PC is 62 s fast, confirmed against Google, Microsoft and GitHub |
| `icore config get/set/list/unset` and precedence | Pass | `project` beats `user`, `env` beats `project`, flag beats `env`; each value reports its source |
| Credential bound to its app | Pass (refused) | using the sign-in with `icore-admin-…` exits 3, `made for https://icore-7405…` |
| Token only to Databricks Apps of the same workspace | Pass (refused) | `attacker.example.com` and another workspace's app: exit 2 |
| `icore uninstall` removes keychain credentials for its own profiles only | Pass | `remove-me` deleted, `keep-me` (other config) kept |
| Windows install, PATH type preserved | Pass | `PATH kind … String; identical to before: True` |

## Security review

An independent reviewer read the code without my conclusions. Every finding was fixed or answered.

| Finding | Severity | Fix | Test |
|---|---|---|---|
| A cloned repo's `.icore.toml` could redirect the token or secret (`app_url`, `host`, `ca_cert`) | blocking | Project files may set only `profile`, `domains`, `output`. Tokens go only to `*.databricksapps.com` apps of the same workspace. Secrets and refresh tokens go only to Databricks workspace hosts | `TestProjectFileCannotRedirectCredentials`, `TestCheckDestination`, `TestCheckWorkspaceHost`, plus live refusals |
| A malicious discovery document could make the browser opener launch a local file | blocking | OAuth endpoints must be https on the workspace host; the browser opener accepts only https on that host | `TestDiscoverRejectsForeignEndpoints` |
| A redirect could name any Databricks tenant | should-fix | Azure hosts are derived from the app URL. Redirect-found hosts need confirmation or `--host` | `TestDiscoverHost` |
| Forged loopback callbacks could abort sign-in; `error=` skipped the state check; server text could inject terminal escapes | should-fix | wrong-state callbacks are answered and ignored; `Printable()` on all server text | `TestLoopbackIgnoresForgedCallbacks`, `TestPrintableStripsControlCharacters` |
| Self-update trusted same-origin checksums only | should-fix | in-process Sigstore verification (release-workflow identity, Rekor, SCT) before the checksum; https only; `--allow-downgrade`; scripts fail when cosign is present but the signature is missing | `TestSigstoreVerifierAgainstPublishedRelease` (real v0.0.2; a tampered copy is rejected), `TestDownloadRefusesBadSignature`, `TestBaseRequiresHTTPS` |
| Supply chain: mutable action tags; signing job also ran tests | should-fix | actions pinned by commit SHA, tools pinned, test job split from signing, `release` environment needs maintainer approval, `v*` tag ruleset (admins only), Dependabot | repository settings verified through the API |
| Fixed temp-file name; Windows `0600` not enforced | should-fix | `CreateTemp` plus an explicit owner-only DACL on Windows | `TestFileStoreRoundTripAndPermissions` |
| OAuth calls followed redirects | consider | no-redirect client for all OAuth calls | — |
| `uninstall` ran `RemoveAll` on `ICORE_*_DIR` | consider | deletes only icore's own files, then the folder if it is empty | live run |
| `install.ps1` downgraded PATH from REG_EXPAND_SZ; no rollback | consider | raw registry read and write with the same kind, plus broadcast; rollback on a failed move | live run |
| Server `x-forwarded-user` fallback (existed before this work) | consider | Not changed here; see open items | — |

Static analysis is clean on Linux, macOS and Windows:
- `staticcheck` reports no findings
- `gosec` reports 0 issues; each accepted pattern carries a `#nosec` with its reason
- `govulncheck` finds no vulnerabilities
- `gitleaks` finds no leaks in the full history

## Found during verification

1. **Service principals need the `workspace-access` entitlement.** Without it the Databricks Apps proxy refuses the token, even with CAN USE on the app. The README, `doctor` hint and error message now say so.
2. **For a service principal, the proxy forwards its application id as `x-forwarded-email`**, as SCIM `Me` confirms. An iCORE role row keyed by that id works.
3. **iCORE caches a "no role" answer for 60 s.** A role granted just after a refused call takes up to a minute to apply.
4. **The workspace's `Date` header uses a one-digit day,** which Go's `http.ParseTime` rejects. `doctor` now parses it.

## Open items

- **Audit trail.** The `icore-cli-ci` role row was written with the same MERGE as `/api/users`: `granted_by` is set, but there is no audit-log entry. `/api/users` accepts only email addresses. A follow-up could let it accept service-principal application ids, so the grant goes through the audited path.
- **Server hardening** (existed before this work). `getServerAuthContext` falls back to `x-forwarded-user` when `x-forwarded-email` is absent. The Databricks Apps proxy overwrites `x-forwarded-*`, but the fallback is unnecessary and should be removed in iCORE.
- **Rotation.** The `icore-cli-ci` secret expires 2027-06-02; rotation steps are in the README CI section.
- **Unpushed iCORE commits.** The iCORE server commits are on the local `dev` branch and not pushed. Deployment `01f1efec…` runs them.
