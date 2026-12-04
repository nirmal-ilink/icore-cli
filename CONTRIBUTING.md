# Contributing to icore

Read [docs/architecture.md](docs/architecture.md) first: it shows where each kind of change belongs.

## Set up

- Go, at the version in `go.mod` (`go 1.27.4`)
- Git
- Optional: `cosign` and `gh` to verify releases by hand

```sh
git clone https://github.com/nirmal-ilink/icore-cli
cd icore-cli
go build -o icore ./cmd/icore
./icore version
```

## Before every commit

```sh
go vet ./...
go test ./...
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0 -quiet ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
go run github.com/zricethezav/gitleaks/v8@v8.30.1 git --redact .
```

CI runs the same checks on Linux, macOS and Windows, plus `go test -race` on Linux.

## Golden files and generated docs

Some files are generated from the code, and a test fails when they drift:

| File | Regenerate with |
|---|---|
| `internal/cli/testdata/help/*.txt` (every `--help`) | `go test ./internal/cli -update` |
| `internal/cli/testdata/json/*.golden` (`--json` output) | the same |
| `docs/json/*.schema.json` (output schemas) | the same |
| `docs/reference.md`, `llms.txt`, `llms-full.txt` | the same |

Run `-update` only after you have decided the change is intended. Then read the diff: it is the change users will see. A change to a JSON field, flag, exit code or command name follows [docs/versioning.md](docs/versioning.md), and goes in [CHANGELOG.md](CHANGELOG.md) under Added, Changed, Deprecated or Breaking.

## Adding a command

1. Put it in the file for its group (`internal/cli/run.go` and so on). Keep iCORE calls in `internal/core/api`, with one method per endpoint.
2. Give it `Short`, a `Long` that says what it changes and which role it needs, and at least two `Example` lines. A test enforces the examples.
3. Add its `--json` result type to `outputContract` in `internal/cli/contract.go`. A test refuses a command without one.
4. Writes need `--dry-run`. Anything destructive asks for confirmation, with `--yes` to skip.
5. Add a unit test against a fake server, and an end-to-end test in `e2e/` against the live app.
6. Run `go test ./internal/cli -update`, then review the new help, schema and reference.

## Adding an MCP tool

Add it to `internal/mcpserver/catalog.go` with `addTool`, the right tier (read, write or destructive) and a tight input schema: enums, bounds, `idField`.

- **Destructive tools:** call `confirmWithHuman` before acting.
- **Tools that take an object id:** check the domain scope with `h.inScope`, or one of the `check*` helpers.
- **Tests:** `TestMCPToolTiers` checks tiers and annotations. Add the tool to `TestMCPMatchesCLIJSON` when a CLI command returns the same data, and to `TestMCPEveryToolLive` in `e2e/`.

## End-to-end tests

The E2E suite runs the **built binary** against a live iCORE app. Use the eval fixtures only.

```sh
go build -o icore ./cmd/icore
ICORE_E2E_BIN=$PWD/icore go test -tags e2e -v ./e2e/ -timeout 60m
```

It uses your normal icore profile, or `ICORE_CLIENT_*` for a service principal.

**Writes are off by default.** Turn on groups with `ICORE_E2E_WRITES=connector,review,run,fullrun`. Every write is on `origin=eval` data, and the test undoes or deletes what it made.

**Sandboxed tests** (`e2e/local_test.go`) use their own config folder, the file credential store and `e2e-` profile names. The OS keychain is shared across config folders, so never use a real profile name there.

To rebuild the verification report from a full run:

```sh
ICORE_E2E_BIN=$PWD/icore go test -tags e2e -json ./e2e/ > e2e.json
go test -json ./... > unit.json
./icore schema > schema.json
go run ./scripts/verify-report -e2e e2e.json -unit unit.json -schema schema.json -out docs/verification/REPORT.md
```

## Style

- Errors say what happened and what to do next. Use `errs.Usagef` for bad input, and an `*errs.Error` with the right exit code and a `Hint` for everything else.
- Never print a token, secret or personal data. Logs go through `internal/core/redact`.
- **Output streams:** stdout carries only the result. Progress, hints, warnings and errors go to stderr.
- **Text:** keep messages and docs plain, short and ASCII. Install scripts must stay ASCII-only.

## Releases

Releases are made by a maintainer:

1. Make sure `main` is green, and that `CHANGELOG.md` has the new version.
2. Push a `vX.Y.Z` tag on a commit on `main`. Only admins can create `v*` tags.
3. The release workflow runs the tests and security gates, then waits for a maintainer's approval in the `release` environment.
4. Once approved, it builds, signs with Sigstore, attests provenance, publishes the release and updates the Homebrew cask.
5. The `install-test` workflow then installs the release on clean runners by every route, and runs real commands.
