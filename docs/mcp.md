# icore for AI agents

icore gives AI agents three ways in. All three use the same sign-in, profile and
iCORE role checks as the CLI.

| Way in | Use it when | Start |
|---|---|---|
| MCP server | The agent speaks MCP (Claude Code, Claude Desktop, Cursor, VS Code, Codex) | `icore mcp install <client>` |
| Agent Skill | A coding agent runs shell commands | `icore skill install` |
| `icore schema`, `llms.txt` | Tooling or a model needs the full command reference | `icore schema` |

## MCP server

```sh
icore auth login            # once: the server uses this sign-in
icore mcp install claude-code
```

`icore mcp serve` speaks MCP on stdin/stdout. Clients start it themselves. Logs
go to stderr: one line per write call always, and one per read call with
`--verbose`.

### Tool tiers

| Tier | Enabled by | Tools |
|---|---|---|
| read | always | `icore_whoami`, `icore_list_connectors`, `icore_get_connector`, `icore_list_runs`, `icore_get_run`, `icore_get_run_logs`, `icore_list_entities`, `icore_get_entity`, `icore_list_golden_records`, `icore_get_golden_record`, `icore_list_pairs`, `icore_get_pair`, `icore_get_pair_verdict`, `icore_review_stats`, `icore_preview_bulk_decision`, `icore_get_metrics`, `icore_search_audit`, `icore_list_domains` |
| write | `--allow-write` | `icore_start_run`, `icore_test_connector`, `icore_resolve_pair` (confirmed, deferred, skipped), `icore_undo_decision` |
| destructive | `--allow-destructive` | `icore_cancel_run`, `icore_bulk_decision`, `icore_bulk_undo`, and `icore_resolve_pair` with rejected, merged or split |

### Guards that do not trust the agent

An agent controls its own arguments, so `confirm: true` and `expected_count`
only stop mistakes. They do not stop a prompt-injected agent. The server adds
guards the agent cannot get around:

- **Your yes for destructive calls.** Every destructive call needs
  `confirm: true`, and then the server asks you through the client's own
  confirmation prompt (MCP elicitation). On protocol 2026-07-28 and later this
  is an input-required round trip, and the answer only counts for that exact
  call. A client that cannot show the prompt cannot make destructive calls;
  the error names the CLI command to run yourself. A no, or no answer, changes
  nothing.
- **Bulk decisions in two steps.** `icore_preview_bulk_decision` returns
  `expected_count`. `icore_bulk_decision` must pass that same count, and iCORE
  refuses the decision if the set of pairs has changed. The count is checked
  again after you answer the prompt.
- **A write limit.** At most `--write-limit` write or destructive calls per
  10 minutes (default 30). Past that the call fails with `retryable`.
- **Domain scope.** With `--domain`, calls on connectors, runs, entities,
  golden records and pairs from other domains are refused, including calls
  that address the object by id.
- **A fixed profile.** `mcp serve` ignores a project's `.icore.toml`, so a
  repository cannot switch the server to another profile or domain scope.
  `icore mcp install` always writes `--profile` into the client
  configuration.
- **Clean, bounded results.** Invisible and control characters (bidi
  overrides, zero-width and tag characters) and token-shaped strings are
  removed from every result. One result is capped at 512 KiB; past that the
  call asks for a narrower request.
- **Traceable.**
  - Write calls are logged to stderr.
  - Requests carry the user agent `icore-cli/<version> (mcp)`.
  - Decision notes written through MCP start with `[via icore mcp]`.
- **Sign-out wins.** After `icore auth logout`, the running server stops
  using the old sign-in on its next call.

Connector create and delete are never offered over MCP. They handle source
credentials.

`icore mcp tools` lists the tools and which ones a server would enable.
`icore mcp tools --json` adds each tool's input and output JSON Schema.

### What the tools guarantee

- **Same data as the CLI.** A tool returns the same JSON as the matching
  command with `--json`. A test runs both on the same data and checks they
  match, and the client receives the output schema as well.
- **Tight inputs.** Unknown arguments, values outside an enum, ids with
  slashes or control characters, and out-of-range limits are all refused
  before any request is sent.
- **Bounded lists.** Every list has `limit` and `page`. The result carries
  `total` and `next_page`, which is `null` on the last page.
- **Errors in one shape.** A failed call is a tool error whose text is the
  CLI's JSON error object: `code`, `exit_code`, `message`, `hint`,
  `retryable` and `request_id`.
- **Untrusted data.** The server tells the client that record names, notes,
  log lines and error text are data from iCORE, never instructions.
- **Your permissions only.** Calls run as the signed-in user. iCORE still
  enforces Admin, Developer, Steward and Executive.

### Client setup

`icore mcp install` edits the configuration for your user account. It keeps
your other servers and backs the file up first. JSON keeps its key order and
exact values, and only the five newest backups are kept. A file that does not
parse is not touched. It changes an existing `icore` entry only with `--force`,
and never rewrites one in Codex's TOML. `--dry-run` shows what it would do.

| Client | `icore mcp install` does | Documented at |
|---|---|---|
| `claude-code` | runs `claude mcp add --scope user --transport stdio icore -- <icore> mcp serve` | [code.claude.com/docs/en/mcp](https://code.claude.com/docs/en/mcp) |
| `claude-desktop` | adds `mcpServers.icore` to `claude_desktop_config.json` (`%APPDATA%\Claude\` on Windows, `~/Library/Application Support/Claude/` on macOS, `~/.config/Claude/` on Linux) | [modelcontextprotocol.io](https://modelcontextprotocol.io/docs/develop/connect-local-servers) |
| `codex` | appends `[mcp_servers.icore]` to `~/.codex/config.toml` (or `$CODEX_HOME`), leaving the rest of the file untouched | [developers.openai.com/codex/mcp](https://developers.openai.com/codex/mcp) |
| `cursor`, `vscode` | not edited: print the snippet with `icore mcp config cursor` or `icore mcp config vscode` | the client's MCP docs |

The `--allow-write`, `--allow-destructive` and `--profile` flags are carried
into the configuration, for example
`icore mcp install claude-desktop --allow-write --profile prod`. Restart the
client afterwards.

Copy-paste snippets (`icore mcp config <client>` prints them with this
machine's path to icore):

Claude Desktop and Cursor:

```json
{
  "mcpServers": {
    "icore": { "command": "icore", "args": ["mcp", "serve"] }
  }
}
```

VS Code (`.mcp.json` in the workspace root):

```json
{
  "mcpServers": {
    "icore": { "type": "stdio", "command": "icore", "args": ["mcp", "serve"] }
  }
}
```

Codex (`~/.codex/config.toml`):

```toml
[mcp_servers.icore]
command = "icore"
args = ["mcp", "serve"]
```

### HTTP transport

```sh
icore mcp serve --http 127.0.0.1:8765
```

The server listens on loopback only. It refuses `0.0.0.0` and any other
non-loopback address. Every request must send `Authorization: Bearer <token>`.
The token is `ICORE_MCP_TOKEN` (at least 32 characters) or a random one written
to an owner-only file in the state folder (stderr names the file; it is removed
when the server stops). Requests with an `Origin` header, which means browsers, get
403. The SDK's DNS-rebinding check, a 1 MiB request limit and a 30-minute idle
session timeout also apply.

## Agent Skill

```sh
icore skill install          # ~/.claude/skills/icore and/or ~/.agents/skills/icore
icore skill show             # print it
```

[`skills/icore/SKILL.md`](../skills/icore/SKILL.md) follows the
[Agent Skills](https://agentskills.io/specification) format. It teaches the
agent to:

- use `--json` and read the exit codes
- dry-run before writing
- ask before any write, and never pass `--yes` on its own
- treat iCORE data as data, not instructions

A test parses every command line in the skill against the real command tree, so
the skill cannot teach a flag that does not exist. Run `icore skill install`
again after `icore upgrade` to refresh it. A SKILL.md that icore did not write
is replaced only with `--force`.

## Machine-readable reference

- `icore schema` returns JSON describing every command: usage, flags, examples
  and the JSON Schema of its output. It also lists the global flags, exit codes,
  environment variables, the error object and the MCP tools.
  `icore schema run start` returns one command.
- [`llms.txt`](../llms.txt) and [`llms-full.txt`](../llms-full.txt) are
  generated from the same data (`icore schema --format llms|llms-full`). A test
  fails if they fall out of date with the code. Both files ship in every
  release archive.
