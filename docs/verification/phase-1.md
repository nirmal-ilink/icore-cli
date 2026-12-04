# Phase 1 verification: installation and distribution

Date: 2026-12-04. Release under test: **v0.0.2** (v0.0.1 was also published; its `install.sh` failed on macOS, see "Found and fixed").

Every row below was run, not assumed. CI evidence comes from public runs at https://github.com/nirmal-ilink/icore-cli/actions.

| Feature | Test type | Result | Evidence |
|---|---|---|---|
| Release builds: macOS arm64/x64, Linux arm64/x64, Windows x64 | `release` workflow on tag `v0.0.2` | Pass | Release assets: 5 archives, `checksums.txt`, `checksums.txt.sigstore.json`, 5 SBOMs, `install.sh`, `install.ps1` |
| Built automatically when a tag is pushed | `release` workflow | Pass | Run 47344… triggered by `push` of `v0.0.2` |
| Checksums signed with Sigstore keyless signing | `cosign verify-blob` on this machine and in CI | Pass | `Verified OK` (identity `…/release.yml@refs/tags/v0.0.2`, issuer `token.actions.githubusercontent.com`) |
| SLSA build provenance | `gh attestation verify` on this machine and in CI | Pass | `predicateType https://slsa.dev/provenance/v1`, builder `…/.github/workflows/release.yml@refs/tags/v0.0.2` |
| `install.sh`, pinned: Linux x64, Linux arm64, macOS arm64, macOS Intel | `install-test` on clean GitHub runners | Pass | `Checksum verified (sha256 ce70…)` → `Installed icore v0.0.2 to /Users/runner/.local/bin/icore` → `icore 0.0.2` |
| `install.sh`, unpinned (latest) | `install-test` | Pass | same, through the `/releases/latest` redirect |
| `install.sh` refuses a tampered archive | `install-test` (a local mirror serves a fake archive against the real `checksums.txt`) | Pass | `checksum mismatch for icore_0.0.2_darwin_amd64.tar.gz …; nothing was installed`, and no binary left behind |
| `install.sh` input validation | local (Git Bash, fake `uname`) | Pass | `--version 'v1;rm -rf /'` → `invalid version`; `v9.9.9` → `could not download checksums.txt` |
| `install.ps1` via `irm \| iex`: PowerShell 7 and Windows PowerShell 5.1 | `install-test` on `windows-latest`, plus locally | Pass | `Checksum verified (sha256 44f6…)`, `Installed icore v0.0.2 to C:\Users\runneradmin\AppData\Local\Programs\icore\icore.exe`, `Added … to your user PATH` |
| `install.ps1` leaves nothing in the caller's session | local, real `irm http://… \| iex` | Pass | `leaked base=False EAP=Continue` |
| `install.ps1` refuses a tampered archive | local mirror | Pass | `checksum mismatch …; nothing was installed`, and no binary left behind |
| Homebrew (macOS) | `install-test` on `macos-latest` | Pass | `Linking Binary 'icore' to '/opt/homebrew/bin/icore'` → `icore 0.0.2` |
| Homebrew (Linux) | `install-test` on `ubuntu-latest` | Pass | `Linking Binary 'icore' to '/home/linuxbrew/.linuxbrew/bin/icore'` → `icore 0.0.2` |
| Direct download plus manual verification | `install-test` `direct-download` | Pass | cosign `Verified OK`, `sha256sum -c` `OK`, attestation verified, `./icore version` |
| `icore version` / `--json` | unit test plus every install job | Pass | `{"version":"0.0.2","commit":…,"go_version":"go1.27.4","os":"darwin","arch":"arm64"}` |
| `icore upgrade`: real self-update | `install-test` (macOS, Linux, Windows): install v0.0.1, run `icore upgrade` | Pass | `Upgraded icore v0.0.1 → v0.0.2 (checksum verified) at D:\a\_temp\old\icore.exe` |
| `icore upgrade` refuses a tampered archive | local mirror, plus unit test | Pass | exit 1 with `checksum mismatch … the download was not installed`; binary hash unchanged |
| `icore upgrade --dry-run`, `--version` | `install-test` plus local | Pass | `Would upgrade v0.0.1 -> v0.0.2 using icore_0.0.2_windows_amd64.zip (dry run, nothing changed)` |
| `icore upgrade` defers to Homebrew | `install-test` homebrew job | Pass | prints `upgrade it with: brew upgrade icore` |
| Update notice: once a day, on stderr, off in CI and with `ICORE_NO_UPDATE_NOTIFIER` | unit tests | Pass (unit only) | `TestNoticeDisabledInCI`, `TestNotifierUsesFreshCacheWithoutNetwork`. Not run end to end: it needs an interactive terminal, and CI correctly suppresses it |
| `icore uninstall` | `install-test` (all OSes) plus local | Pass | binary, config and state removed; Windows user PATH entry removed (`PATH entry … removed`) |
| Destructive command without a terminal asks for `--yes` | unit test plus local | Pass | exit 2, `confirmation required in a non-interactive session`, hint `re-run with --yes` |
| Unit tests (release, checksum, extract, replace, CLI errors) | `ci` on Ubuntu, macOS, Windows (plus race detector on Linux) | Pass | 17 tests |
| Dependency audit (`govulncheck`) and secret scan (`gitleaks`, full history) | `ci` audit job | Pass | `No vulnerabilities found`, `no leaks found` |
| Cold start | local, Windows 11, 30 runs of `icore version` | Pass | median 39 ms, max 56 ms (PowerShell launch overhead included), 9.4 MB binary |
| `icore.ilink-digital.com/install.sh` and `/install.ps1` | local Next.js server, plus live check | **Not live** | locally `307 → github.com/…/releases/latest/download/install.sh → 200` (commit e7bb901 on `fabric-dev`). Live site returns `404` until that change is deployed |

## Found and fixed during verification

1. **macOS `install.sh`** (v0.0.1) failed with `ARCH: unbound variable`. The macOS system shell read the non-ASCII `…` that followed `$ARCH` as part of the variable name. Scripts and CLI messages are now plain ASCII, the failing step now fails CI, and the fix shipped as v0.0.2.
2. **Install-method detection** misread Windows paths when it ran on Unix. Caught by the macOS and Linux CI unit tests.
3. **`sigstore/cosign-installer@v4`** does not exist as a major tag. It is pinned to `v4.1.4`. The first `v0.0.1` tag produced no release, so it was moved to the fixed commit.

## Deferred, with the reason

| Item | Why it isn't shipped |
|---|---|
| npm wrapper (`npx … icore mcp serve`) | Needs an npm scope you own and an `NPM_TOKEN` secret in the repo. It won't be built until it can be published and tested. |
| `icore.ilink-digital.com` short URLs | The redirect is built and tested locally. Deploying it needs `az` signed in to the Embedash tenant (it is signed in to the iLink tenant), followed by the landing-site image build and deploy. |
| Apple notarization and Windows Authenticode | Need paid certificates. Not needed for `curl \| sh`, `irm \| iex`, Homebrew (the cask clears quarantine) or npm. Directly downloaded `.exe` files will show a SmartScreen prompt. |
| `icore doctor` and one real iCORE command in the install test | Arrive with Phase 2 (sign-in), then get added to `install-test`. |
