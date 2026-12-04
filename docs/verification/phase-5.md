# Phase 5 verification: AI agents

Date: 2026-12-04. Build: `main`, to be released as v0.4.0. The local runs used the same code.

## Requirements and evidence

| Requirement | How it is met | Evidence |
|---|---|---|
| `icore mcp serve` on stdio, built on the same core library and auth | It uses the official Go SDK (`modelcontextprotocol/go-sdk` v1.9.0). Tools call `internal/core/api` through the same `App.API` (profile, keychain, destination checks) as every command. stdout carries only MCP; logs go to stderr. | Live: the built binary, started by an MCP client (`CommandTransport`), passes `TestMCPStdioReadTools`. Claude Code 2.1.318 reports "✔ Connected" for the installed server. |
| Optional streamable HTTP | `--http` on loopback only (refuses `0.0.0.0`, LAN and hostnames). It needs a bearer token (constant-time check) and refuses requests with an `Origin` header. The SDK's DNS-rebinding check, a 1 MiB request cap and read timeouts also apply. | `TestMCPHTTPGuard`, `TestMCPHTTPServesEndToEnd`. Live: `TestMCPHTTPLoopback` (no token gives 401; with the token, `icore_whoami` works). |
| A curated set of tools with tight schemas, not one per endpoint | 25 tools. Inputs have enums, bounds, id patterns (no `/`, control characters or `.`/`..`) and `additionalProperties: false`. Outputs reuse the CLI's `--json` schema generator. | `TestMCPToolTiers`, `TestMCPPagingAndErrors`. `TestMCPMatchesCLIJSON`: every read tool returns exactly the CLI's `--json` for the same data, and the SDK validates each result against its output schema. |
| Read-only by default; writes need `--allow-write`; destructive tools need explicit opt-in | Three tiers. Tools outside the enabled tiers are not registered. On the write tier, `icore_resolve_pair` accepts only confirmed, deferred and skipped. Connector create and delete are never offered. | `TestMCPToolTiers`. Live: a write tool is absent on the read-only server. |
| Destructive calls safe against a prompt-injected agent | `confirm: true` is required, and then the human answers yes in the client's confirmation prompt (elicitation). On protocol 2026-07-28 and later this is an input-required round trip whose answer is HMAC-bound to the exact call. A client that cannot ask is refused. | `TestMCPWriteGuards` (no prompt, user says no: nothing reaches iCORE). `TestMCPConfirmOnLegacyProtocol`. `TestMCPConfirmationIsBoundToTheCall`. Live: `TestMCPStdioDestructiveNeedsHuman` (cancel refused; the run stays succeeded). |
| Setup snippets and `icore mcp install` where it is reliable | `install` covers Claude Code (`claude mcp add --scope user`), Claude Desktop (JSON merge) and Codex (TOML table append): the clients whose config locations their vendors document. Cursor and VS Code get snippets from `icore mcp config`. | `TestMCPInstallJSONMerge`, `TestMCPInstallJSONKeepsOrderAndValues`, `TestMCPInstallCodexAppends`, `TestMCPInstallCodexFindsAnyForm`, `TestMCPInstallPrunesBackups`, `TestMCPClientSnippets`. Live, in throwaway config folders: Claude Code connected to the server; `codex mcp get icore` read the table back. |
| Agent Skill at `skills/icore/SKILL.md` plus `icore skill install` | agentskills.io frontmatter. It covers `--json`, exit codes, asking before writes, and treating data as data. Embedded in the binary; installs to `~/.claude/skills` and `~/.agents/skills`. | `TestSkillFollowsAgentSkillsSpec`. `TestSkillCommandsAreReal` parses all 32 command lines in the skill against the real command tree, flags included. `TestSkillInstall`. |
| `llms.txt` and `llms-full.txt` generated from the command tree | `icore schema --format llms\|llms-full`, written at the repo root and shipped in every release archive. | `TestLLMsFilesUpToDate` fails if they drift from the code. |
| `icore schema` (full command and flag tree as JSON) | Every command with usage, flags, examples and the JSON Schema of its output. Also global flags, exit codes, environment variables, the error object and the MCP tools. | `TestSchemaCoversEveryCommand`, `TestSchemaCommand`. |

## Live end-to-end (built binary, live iCORE, eval data)

| Test | Result |
|---|---|
| `TestMCPStdioReadTools`: 14 read tools over stdio, live parity with `connector get --json`, `not_found` mapping, no write tools | pass |
| `TestMCPStdioResolveAndUndoOnEval`: write tier refuses `rejected`; `deferred` on an eval pair is seen by the CLI, then undone | pass |
| `TestMCPStdioConnectorTestOnEval`: `icore_test_connector` on the eval smoke connector | pass |
| `TestMCPHTTPLoopback`: non-loopback refused, 401 without the token, whoami over HTTP | pass |
| `TestMCPStdioDestructiveNeedsHuman`: cancel with `--allow-destructive` and `confirm: true` from a client that cannot ask the user is refused | pass |
| `TestIdentity`, `TestReadCommands` (regression) | pass |

## Security review

An independent reviewer read the Phase 5 code. There were no critical or high findings. Every finding was fixed:

| Finding | Fix |
|---|---|
| M1 `confirm`/`expected_count` come from the agent | Destructive calls need the human's yes in the client prompt, HMAC-bound to the call; handlers also check `confirm` themselves. |
| M2 The write tier could loop many decisions or runs | A write limit per 10 minutes (`--write-limit`, default 30); confirmation-only round trips are not counted. |
| M3 A project `.icore.toml` could change the server's profile or domains | `mcp serve` ignores project files; `mcp install` and `mcp config` always pin `--profile`. |
| M4 `--domain` was not enforced on id-addressed tools | Connector, run, entity, golden record and pair tools check the object's domain; a run is checked through its connector or entity. |
| L1 Unbounded results | Each result is capped at 512 KiB, with a "narrow the request" error. |
| L2 Hostile text in results | Every string is cleaned of Cf, control and line-separator characters and token shapes (`redact.Text`). |
| L3 `.`/`..` ids passed the schema | The schema refuses them, as `checkID` does. |
| L4 JSON merge could panic on `null`, lose big numbers and reorder keys | An order-preserving raw merge: values kept byte-exact, `null` treated as empty, anything that is not an object refused. |
| L5 Codex duplicate detection was text-based | The file is parsed with a TOML library (any form of `mcp_servers.icore` is found), and the result is checked to parse before writing. |
| L6 `claude` ran in the cwd; `--force` could lose the old entry; names could start with `-` | `claude` runs from the home folder; a project-scoped entry is never replaced; the old entry is restored if the add fails; names must start with a letter or digit. |
| L7 PowerShell quoting in the printed command | PowerShell quoting on Windows (`''`, with `&` for a quoted command). |
| L8 Agent actions looked like the user's | User agent `icore-cli/<v> (mcp)`; notes start with `[via icore mcp]`. |
| Hardening | fsync before rename; backups pruned to 5; HTTP read timeouts and header cap; the server notices `icore auth logout`. |

Tests pass on Windows. `staticcheck` (including the e2e package), `go vet` for Windows, Linux and macOS, `gosec` (five justified `#nosec` annotations: `claude` runs with argv and no shell; reads are limited to regular files), `govulncheck` and `gitleaks` are all clean.

## Not done, and why

- **`icore mcp install cursor` and `vscode`:** Cursor's docs could not be retrieved, and VS Code is moving its MCP configuration location. icore prints the snippet instead of editing a file it cannot verify.
- **Destructive tools in clients without elicitation:** they are refused by design. Whether a given client supports elicitation is up to its vendor. Claude Code's support will be checked in the Phase 7 agent smoke test.
