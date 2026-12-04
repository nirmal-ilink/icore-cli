# Architecture

icore is one Go binary with two front ends, the command line and an MCP server for AI agents. Both run on the same core library, so they share sign-in, configuration, safety rules and error codes.

```
                 cmd/icore  (main: signals, exit code)
                     │
               internal/cli  ── command line: flags, prompts, output formats
                │        │
                │        ├── internal/mcpserver   ── MCP tools for AI agents (via the Host interface)
                │        ├── internal/agentsetup  ── MCP client configs, Agent Skill install
                │        ├── internal/release     ── release check, signed self-upgrade
                │        └── internal/contract    ── JSON Schema of every --json output
                │
        internal/core  (no dependency on the CLI)
          ├── api      typed calls to the iCORE HTTP API
          ├── client   HTTP: auth header, retries, redirects off, error classes, debug log
          ├── auth     Databricks OAuth (PKCE, M2M), keychain / file store, destination checks
          ├── config   profiles, precedence (flags > env > .icore.toml > user config)
          ├── errs     error type, exit codes, JSON error object
          ├── redact   secret and personal-data removal for logs and agent results
          └── paths    config and state folders
        internal/fsutil  atomic, link-safe file writes
```

Dependencies point downwards only. `internal/core` imports nothing above it, and the MCP server reaches the CLI only through a two-method `Host` interface (an authenticated API client and the selected profile), so it can be tested on its own.

## Packages

| Package | Responsibility | Read first |
|---|---|---|
| `cmd/icore` | Process entry: Ctrl-C handling, exit code | `main.go` |
| `internal/cli` | One file per command group (`run.go`, `review.go`, ...). Shared plumbing: `root.go` (global flags, command tree), `runtime.go` (config, HTTP client, sign-in, building the API client), `output.go` (table/json/yaml/jsonl), `kit.go` (paging, prompts, id checks), `contract.go` (which Go type each command prints) | `root.go`, `runtime.go` |
| `internal/mcpserver` | Tool catalog with input/output schemas and tiers (`catalog.go`), guards that do not trust the agent (`guard.go`), loopback HTTP transport (`http.go`) | `server.go` |
| `internal/agentsetup` | Writing icore into Claude Code / Claude Desktop / Codex configs without disturbing other entries; installing SKILL.md | `doc.go` |
| `internal/release` | Latest-version check, download, Sigstore verification, in-place replace | `release.go`, `verify.go` |
| `internal/contract` | JSON Schema generation from Go types (`docs/json`, `icore schema`, MCP output schemas) | `schema.go` |
| `internal/core/api` | One method per iCORE endpoint, mapping server shapes to the stable snake_case CLI view | `api.go`, `runs.go` |
| `internal/core/client` | The single HTTP path: token, request id, safe retries, error classification, redacted debug log | `client.go` |
| `internal/core/auth` | Browser and paste sign-in, service principals, token refresh with an OS lock, credential storage, where tokens may be sent | `source.go`, `destination.go` |
| `internal/core/config` | TOML user config, project `.icore.toml`, environment, precedence, validation | `config.go` |
| `internal/core/errs` | The error contract shared by CLI and MCP | `errs.go` |
| `internal/core/redact` | What counts as a secret or personal data, and removing it | `redact.go`, `personal.go` |
| `skills` | The embedded Agent Skill (`skills/icore/SKILL.md`) | |

## How a command runs

`icore pair resolve A::B --decision confirmed --run R --json`

1. **Parse.** `cli` parses the flags, validates the ids and the decision, and asks for confirmation if the decision can merge records.
2. **Configure.** `runtime.go` resolves the configuration (flags, then env, then project file, then user config), builds the HTTP client (TLS, CA, proxy) and picks a credential: env token, service principal or stored sign-in.
3. **Check the destination.** Before any token is sent, `auth.CheckDestination` confirms the app is a Databricks App in the same workspace as the token.
4. **Call.** `api.ResolvePair` sends the request through `client.Do`. The request gets an id and a bearer token, follows no redirects, and is not retried because the write is not idempotent.
5. **Print.** `client` classifies an iCORE error, and `errs` turns it into an exit code. On success, `output.go` prints the result type that `contract.go` names for this command; its schema is in `docs/json`.

## How an MCP tool call runs

1. **Gate.** The client calls `icore_resolve_pair`. The SDK validates the arguments against the tool's input schema; unknown fields, out-of-range values and malformed ids never reach the handler.
2. **Limit.** Write and destructive tools take a slot from the write budget.
3. **Scope.** With `--domain`, the pair's domain is checked.
4. **Confirm.** For `rejected`, `merged` and `split`, the human is asked through the client's confirmation prompt (elicitation). On protocol 2026-07-28 this is an input-required round trip whose answer is HMAC-bound to the exact call.
5. **Call.** The call goes through the same `api` method the CLI uses.
6. **Clean.** The result has invisible characters and token-shaped strings removed, and is capped at 512 KiB.

## Where the contract is pinned

| Contract | Pinned by |
|---|---|
| `--help` text of every command | `internal/cli/testdata/help/*.txt` (golden) |
| `--json` output | `internal/cli/testdata/json/*.golden` and `docs/json/*.schema.json` |
| Command reference, llms.txt | `docs/reference.md`, `llms.txt`, `llms-full.txt` (generated, tested for drift) |
| MCP tools = CLI output | `TestMCPMatchesCLIJSON` |
| Agent Skill commands exist | `TestSkillCommandsAreReal` |
| Behaviour against a real iCORE | `e2e/` (built binary, live app), summarised in `docs/verification/REPORT.md` |

See [CONTRIBUTING.md](../CONTRIBUTING.md) for how to change any of them.
