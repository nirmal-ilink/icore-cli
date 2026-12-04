# scripts

| File | What it is |
|---|---|
| `install.sh` | The macOS and Linux installer, published with every release (`curl -fsSL .../install.sh \| sh`). POSIX sh, ASCII only. It checks the archive's SHA-256, and the signature or provenance when `cosign` or a signed-in `gh` is available. |
| `install.ps1` | The Windows installer (`irm .../install.ps1 \| iex`): the same checks, per-user install, no admin rights. |
| `verify-report/` | Builds `docs/verification/REPORT.md` from `go test -json` output of the end-to-end and unit tests (see CONTRIBUTING.md). |

The install scripts are tested on clean runners after every release by `.github/workflows/install-test.yml`.
