# icore command reference

Generated from the command tree by `icore schema --format markdown`; do not edit by hand.
Every command also takes the [global flags](#global-flags). `icore <command> --help` shows the same text.

## Commands

| Command | What it does |
|---|---|
| [`icore audit export`](#icore-audit-export) | Export the audit log as CSV |
| [`icore audit list`](#icore-audit-list) | List audit events, newest first |
| [`icore auth login`](#icore-auth-login) | Sign in with your browser (or a token) |
| [`icore auth logout`](#icore-auth-logout) | Remove the stored credential for a profile |
| [`icore auth status`](#icore-auth-status) | Show who you are signed in as |
| [`icore auth token`](#icore-auth-token) | Print a current access token |
| [`icore config get`](#icore-config-get) | Print the effective value of a setting |
| [`icore config list`](#icore-config-list) | List every stored setting |
| [`icore config set`](#icore-config-set) | Store a setting in the user config |
| [`icore config unset`](#icore-config-unset) | Remove a setting from the user config |
| [`icore connector create`](#icore-connector-create) | Create a connector from a spec file |
| [`icore connector delete`](#icore-connector-delete) | Delete a connector and its stored secret |
| [`icore connector get`](#icore-connector-get) | Show one connector (never its secret) |
| [`icore connector list`](#icore-connector-list) | List connectors |
| [`icore connector test`](#icore-connector-test) | Test a saved connector's connection |
| [`icore doctor`](#icore-doctor) | Check that icore can reach and use iCORE |
| [`icore domain list`](#icore-domain-list) | List domains with their entity and connector counts |
| [`icore entity get`](#icore-entity-get) | Show a master entity and its attributes |
| [`icore entity list`](#icore-entity-list) | List master entities |
| [`icore golden evidence`](#icore-golden-evidence) | Print a golden record's evidence pack |
| [`icore golden get`](#icore-golden-get) | Show a golden record with its attributes and history |
| [`icore golden list`](#icore-golden-list) | List golden records of an entity |
| [`icore init`](#icore-init) | Set up icore: app URL, sign-in and defaults |
| [`icore mcp config`](#icore-mcp-config) | Print the MCP configuration for a client |
| [`icore mcp install`](#icore-mcp-install) | Add icore's MCP server to a client's configuration |
| [`icore mcp serve`](#icore-mcp-serve) | Serve MCP on stdio (or local HTTP) |
| [`icore mcp tools`](#icore-mcp-tools) | List the MCP tools and which ones a server would enable |
| [`icore metrics`](#icore-metrics) | Show iCORE's dashboard metrics |
| [`icore pair get`](#icore-pair-get) | Show a pair: both records side by side and its decision history |
| [`icore pair list`](#icore-pair-list) | List match pairs |
| [`icore pair resolve`](#icore-pair-resolve) | Record a steward decision on a pair |
| [`icore pair undo`](#icore-pair-undo) | Undo your latest decision on a pair |
| [`icore pair verdict`](#icore-pair-verdict) | Show the AI verdict stored for a pair |
| [`icore review bulk`](#icore-review-bulk) | Apply one decision to every pair matching filters |
| [`icore review bulk-undo`](#icore-review-bulk-undo) | Undo a bulk decision |
| [`icore review stats`](#icore-review-stats) | Count pairs in the review queue by category and decision |
| [`icore run cancel`](#icore-run-cancel) | Cancel a run |
| [`icore run get`](#icore-run-get) | Show a run and its stages |
| [`icore run list`](#icore-run-list) | List pipeline runs, newest first |
| [`icore run logs`](#icore-run-logs) | Show a run's log lines |
| [`icore run start`](#icore-run-start) | Start a pipeline run |
| [`icore run wait`](#icore-run-wait) | Wait for a run to finish |
| [`icore schema`](#icore-schema) | Describe every command, flag and output as JSON |
| [`icore shell`](#icore-shell) | Open the interactive session (what icore on its own opens) |
| [`icore skill install`](#icore-skill-install) | Copy the icore skill into your agents' skill folders |
| [`icore skill show`](#icore-skill-show) | Print the icore SKILL.md |
| [`icore uninstall`](#icore-uninstall) | Remove icore, its credentials, configuration and saved state |
| [`icore upgrade`](#icore-upgrade) | Upgrade icore to the latest release |
| [`icore version`](#icore-version) | Print the icore version |

## Global flags

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--app-url` | string |  | iCORE app URL (env ICORE_APP_URL) |
| `--ca-cert` | string |  | PEM file with extra CA certificates (env ICORE_CA_CERT) |
| `--debug` | bool |  | like --verbose, plus headers and bodies (secrets and tokens redacted, bodies truncated) |
| `--domain` | stringSlice |  | limit to these domains (repeatable; env ICORE_DOMAINS) |
| `--host` | string |  | Databricks workspace URL for sign-in (env ICORE_HOST) |
| `--json` | bool |  | print machine-readable JSON (also for errors) |
| `--no-color` | bool |  | no colour (also NO_COLOR=1 or TERM=dumb; colour is only used on terminals) |
| `-o`, `--output` | string |  | output format: table, json, yaml or jsonl (env ICORE_OUTPUT) |
| `-p`, `--profile` | string |  | profile to use (env ICORE_PROFILE) |
| `-q`, `--quiet` | bool |  | print only ids, one per line (lists), and no hints |
| `-v`, `--verbose` | bool |  | log one line per request to stderr (method, URL, status, time, request id) |
| `-y`, `--yes` | bool |  | do not ask for confirmation |

## Exit codes

| Code | Name | Meaning |
|---|---|---|
| 0 | `ok` | success |
| 1 | `error` | general error; also a failed run (run wait, run start --wait) and a failed connection test |
| 2 | `usage` | bad flag, argument or input, or a confirmation is needed (--yes when there is no terminal) |
| 3 | `auth` | not signed in, token rejected, or the iCORE role does not allow it |
| 4 | `not_found` | not found |
| 5 | `conflict` | a run is already active, the bulk set changed since the preview, or a decision is no longer the latest |
| 6 | `retryable` | rate limited, iCORE or Databricks busy, the app not running, or a wait that hit --timeout |
| 7 | `network` | network or TLS error |
| 130 | `interrupted` | interrupted (Ctrl-C) |

With `--json` (or `-o json`/`yaml`/`jsonl`) an error is written to stderr as `{"error": {"code", "exit_code", "message", "hint", "retryable", "request_id"}}`.

## Environment variables

| Variable | Meaning |
|---|---|
| `ICORE_PROFILE` | profile to use |
| `ICORE_APP_URL` | iCORE app URL |
| `ICORE_HOST` | Databricks workspace URL (sign-in) |
| `ICORE_DOMAINS` | default domain scope, comma separated |
| `ICORE_OUTPUT` | table, json, yaml or jsonl |
| `ICORE_CA_CERT` | PEM file with extra CA certificates |
| `ICORE_OAUTH_CLIENT_ID` | OAuth client for browser sign-in (default databricks-cli) |
| `ICORE_CLIENT_ID` | service principal client id (CI sign-in) |
| `ICORE_CLIENT_SECRET` | service principal secret (CI sign-in) |
| `ICORE_TOKEN` | a Databricks OAuth access token to use as is |
| `ICORE_CONFIG_DIR` | override the config folder |
| `ICORE_STATE_DIR` | override the state folder (update checks, fallback credentials) |
| `ICORE_CREDENTIAL_STORE` | keychain or file (default: keychain, file if none) |
| `ICORE_NO_UPDATE_NOTIFIER` | set to 1 to turn off the new-version notice |
| `ICORE_RELEASES_URL` | mirror of the GitHub Releases layout (https only) |
| `ICORE_TELEMETRY` | 0 turns off every call icore makes on its own (the release check); icore sends no telemetry |
| `ICORE_MCP_TOKEN` | bearer token for icore mcp serve --http (at least 32 characters) |
| `NO_COLOR` | any value turns colour off |
| `HTTPS_PROXY / NO_PROXY` | proxy settings, honoured for every request |

## audit

### icore audit export

Export the audit log as CSV

Export audit events as CSV (iCORE's export, up to 50,000 rows) to a file, or to stdout with --file -. An existing file is not overwritten unless you pass --force.

```
icore audit export [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--file` | string |  | where to write the CSV (- for stdout) |
| `--force` | bool |  | overwrite the file if it exists |
| `--module` | string |  | auth, dashboard, connectors, pipeline, match-review, users, steward or system |
| `--since` | string |  | from this date (YYYY-MM-DD) |
| `--status` | string |  | success, failure or warning |
| `--until` | string |  | up to this date (YYYY-MM-DD) |
| `--user` | string |  | events by users whose email contains this text |

Examples:

```sh
icore audit export --since 2026-11-01 --file audit.csv
icore audit export --module users --file - | head
```

`--json` output: [audit_export.schema.json](json/audit_export.schema.json)

### icore audit list

List audit events, newest first

```
icore audit list [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--all` | bool |  | return every item (ignores --limit and --page) |
| `--limit` | int | `25` | maximum number of items to return |
| `--module` | string |  | auth, dashboard, connectors, pipeline, match-review, users, steward or system |
| `--page` | int | `1` | page number (pages are --limit items long) |
| `--since` | string |  | from this date (YYYY-MM-DD) |
| `--status` | string |  | success, failure or warning |
| `--until` | string |  | up to this date (YYYY-MM-DD) |
| `--user` | string |  | events by users whose email contains this text |

Examples:

```sh
icore audit list
icore audit list --since 2026-12-01 --user alice --module users --json
```

`--json` output: [audit_list.schema.json](json/audit_list.schema.json)

## auth

### icore auth login

Sign in with your browser (or a token)

Sign in to the Databricks workspace behind your iCORE app and store the
credential in the OS keychain for the selected profile.

By default this opens your browser. On a machine without one (SSH, containers)
use --no-browser: open the printed link anywhere, sign in, and paste back the
address your browser ends on. --with-token reads an existing Databricks OAuth
access token from stdin; it is not refreshed, so it stops working when it expires.

```
icore auth login [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--client-id` | string |  | OAuth client id (default: the profile's client_id, else databricks-cli) |
| `--no-browser` | bool |  | print the sign-in URL instead of opening a browser |
| `--with-token` | bool |  | read an access token from stdin instead of signing in |

Examples:

```sh
icore auth login
icore auth login --profile staging
icore auth login --no-browser
databricks auth token --host https://adb-123.0.azuredatabricks.net | jq -r .access_token | icore auth login --with-token
```

`--json` output: [auth_login.schema.json](json/auth_login.schema.json)

### icore auth logout

Remove the stored credential for a profile

Delete the profile's stored credential from this machine. The token itself
stays valid at Databricks until it expires (about an hour); refresh tokens can
be revoked by a workspace admin.

```
icore auth logout
```

Examples:

```sh
icore auth logout
icore auth logout --profile staging
```

`--json` output: [auth_logout.schema.json](json/auth_logout.schema.json)

### icore auth status

Show who you are signed in as

Show the selected profile, how it authenticates, and the identity and role
iCORE sees for it (from GET /api/me). Exits 3 when not signed in or when the
credential is rejected.

```
icore auth status
```

Examples:

```sh
icore auth status
icore auth status --profile staging --json
```

`--json` output: [auth_status.schema.json](json/auth_status.schema.json)

### icore auth token

Print a current access token

Print an access token for the profile, renewing it first if it is about to
expire. Useful for calling the iCORE API with other tools. Treat the output as a
secret.

```
icore auth token
```

Examples:

```sh
icore auth token
curl -H "Authorization: Bearer $(icore auth token)" "$(icore config get app_url)/api/me"
```

`--json` output: [auth_token.schema.json](json/auth_token.schema.json)

## config

### icore config get

Print the effective value of a setting

Print the value icore will use for a setting, after applying flags, environment, project file, user config and defaults. --json also says where it came from.

```
icore config get <key>
```

Examples:

```sh
icore config get app_url
icore config get output --json
```

`--json` output: [config_get.schema.json](json/config_get.schema.json)

### icore config list

List every stored setting

```
icore config list
```

Examples:

```sh
icore config list
icore config list --json
```

`--json` output: [config_list.schema.json](json/config_list.schema.json)

### icore config set

Store a setting in the user config

```
icore config set <key> <value>
```

Examples:

```sh
icore config set app_url https://icore-123.0.azure.databricksapps.com
icore config set default_profile staging
```

`--json` output: [config_set.schema.json](json/config_set.schema.json)

### icore config unset

Remove a setting from the user config

```
icore config unset <key>
```

Examples:

```sh
icore config unset domains
icore config unset ca_cert --profile staging
```

`--json` output: [config_unset.schema.json](json/config_unset.schema.json)

## connector

### icore connector create

Create a connector from a spec file

Create a connector from a YAML or JSON spec. The spec holds everything except the
secret; icore asks for the secret (no echo), or reads it from stdin
(--secret-stdin) or an environment variable (--secret-env NAME).

Spec fields: type, name, domain, description, tags, settings (the type's
connection fields), tables (schema, table, load_type full|incremental,
watermark_column). Secret field per type: sqlserver/oracle/sap/postgresql/
mysql/redshift/snowflake password, databricks token, fabric clientSecret,
cosmosdb accountKey, bigquery serviceAccountKey.

Example spec (sqlserver):
  type: sqlserver
  name: CRM production
  domain: healthcare
  settings: {server: crm.example.com, port: 1433, database: crm, user: icore_reader}
  tables:
    - {schema: dbo, table: providers, load_type: full}

Requires the Admin or Developer role. Not retried automatically: if the
connection drops, check with icore connector list before creating again.

```
icore connector create -f <spec> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--dry-run` | bool |  | validate the spec and show the request without sending it |
| `-f`, `--file` | string |  | spec file (YAML or JSON), or - for stdin |
| `--secret-env` | string |  | read the secret from this environment variable |
| `--secret-stdin` | bool |  | read the secret from stdin |

Examples:

```sh
icore connector create -f crm.yaml
icore connector create -f crm.yaml --secret-env CRM_PASSWORD
icore connector create -f crm.yaml --dry-run --json
cat crm.json | icore connector create -f - --secret-env CRM_PASSWORD
```

`--json` output: [connector_create.schema.json](json/connector_create.schema.json)

### icore connector delete

Delete a connector and its stored secret

Delete a connector and the secret iCORE stored for it. This cannot be undone.
Asks for confirmation in a terminal; scripts must pass --yes. Requires the Admin
or Developer role.

```
icore connector delete <connector-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--dry-run` | bool |  | show the request without sending it |

Examples:

```sh
icore connector delete 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
icore connector delete 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1 --yes --json
```

`--json` output: [connector_delete.schema.json](json/connector_delete.schema.json)

### icore connector get

Show one connector (never its secret)

```
icore connector get <connector-id>
```

Examples:

```sh
icore connector get 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
icore connector get 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1 --json
```

`--json` output: [connector_get.schema.json](json/connector_get.schema.json)

### icore connector list

List connectors

```
icore connector list [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--all` | bool |  | return every item (ignores --limit and --page) |
| `--limit` | int | `100` | maximum number of items to return |
| `--origin` | string |  | only real, eval or demo connectors |
| `--page` | int | `1` | page number (pages are --limit items long) |
| `--type` | string |  | only this connector type (e.g. sqlserver, databricks) |

Examples:

```sh
icore connector list
icore connector list --domain healthcare --type sqlserver
icore connector list -q            # ids only
```

`--json` output: [connector_list.schema.json](json/connector_list.schema.json)

### icore connector test

Test a saved connector's connection

Ask iCORE to connect to the source with the connector's saved settings and secret.
Databricks sources are checked with a SQL query; other sources run a short
Databricks job, which can take up to about two minutes. Exits 1 when the
connection fails. Requires the Admin or Developer role.

```
icore connector test <connector-id>
```

Examples:

```sh
icore connector test 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
icore connector test 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1 --json
```

`--json` output: [connector_test.schema.json](json/connector_test.schema.json)

## doctor

### icore doctor

Check that icore can reach and use iCORE

Run checks on configuration, network and TLS, clock, credential, the iCORE
API and the icore version, and print a fix for each problem. Exits 0 when no
check fails (warnings allowed), 1 otherwise.

```
icore doctor
```

Examples:

```sh
icore doctor
icore doctor --profile staging --json
```

`--json` output: [doctor.schema.json](json/doctor.schema.json)

## domain

### icore domain list

List domains with their entity and connector counts

List the business domains that hold master entities or connectors (eval data left out). Use one as --domain or `icore config set domains`.

```
icore domain list
```

Examples:

```sh
icore domain list
icore domain list -q
```

`--json` output: [domain_list.schema.json](json/domain_list.schema.json)

## entity

### icore entity get

Show a master entity and its attributes

```
icore entity get <entity-id>
```

Examples:

```sh
icore entity get 92237bcf-8fb9-5212-89f5-3badea5cd258
icore entity get 92237bcf-8fb9-5212-89f5-3badea5cd258 --json
```

`--json` output: [entity_get.schema.json](json/entity_get.schema.json)

### icore entity list

List master entities

```
icore entity list [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--active` | bool |  | only active entities |
| `--all` | bool |  | return every item (ignores --limit and --page) |
| `--limit` | int | `100` | maximum number of items to return |
| `--page` | int | `1` | page number (pages are --limit items long) |

Examples:

```sh
icore entity list
icore entity list --active --domain healthcare -q
```

`--json` output: [entity_list.schema.json](json/entity_list.schema.json)

## golden

### icore golden evidence

Print a golden record's evidence pack

Print iCORE's evidence pack for a golden record: the record, its source
mappings, version history, governance actions and approval chain, as one JSON
document (for audits). Always JSON.

```
icore golden evidence <record-id> --entity <entity-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--entity` | string |  | master entity id (required) |

Examples:

```sh
icore golden evidence 76d6eafd-... --entity 92237bcf-...
icore golden evidence 76d6eafd-... --entity 92237bcf-... > evidence.json
```

`--json` output: [golden_evidence.schema.json](json/golden_evidence.schema.json)

### icore golden get

Show a golden record with its attributes and history

```
icore golden get <record-id> --entity <entity-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--entity` | string |  | master entity id (required) |

Examples:

```sh
icore golden get 76d6eafd-... --entity 92237bcf-...
icore golden get 76d6eafd-... --entity 92237bcf-... -o yaml
```

`--json` output: [golden_get.schema.json](json/golden_get.schema.json)

### icore golden list

List golden records of an entity

List golden records of a master entity. National identifiers are masked by iCORE.

```
icore golden list --entity <entity-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--all` | bool |  | return every item (ignores --limit and --page) |
| `--entity` | string |  | master entity id (required) |
| `--include-retired` | bool |  | include retired records |
| `--limit` | int | `25` | maximum number of items to return |
| `--page` | int | `1` | page number (pages are --limit items long) |

Examples:

```sh
icore golden list --entity 92237bcf-8fb9-5212-89f5-3badea5cd258
icore golden list --entity 92237bcf-... --all -o jsonl > records.jsonl
```

`--json` output: [golden_list.schema.json](json/golden_list.schema.json)

## init

### icore init

Set up icore: app URL, sign-in and defaults

Walk through first-time setup for a profile: the iCORE app URL, the
Databricks workspace it runs in, sign-in, and a default domain scope.

Every prompt has a flag, so setup can run with no prompts at all
(scripts, CI): pass --app-url and the other values, plus --yes to accept
defaults. Without a terminal, init never prompts.

```
icore init [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--default` | bool |  | make this the default profile |
| `--no-browser` | bool |  | sign in by pasting a URL instead of opening a browser |
| `--no-login` | bool |  | save the profile without signing in |

Examples:

```sh
icore init
icore init --profile staging --app-url https://icore-123.0.azure.databricksapps.com
icore init --app-url https://icore-123.0.azure.databricksapps.com --domain healthcare --no-login --yes
```

`--json` output: [init.schema.json](json/init.schema.json)

## mcp

### icore mcp config

Print the MCP configuration for a client

Print what to add to an MCP client's configuration to start icore's MCP
server, for copy and paste. Changes nothing. Clients: claude-code, claude-desktop, codex, cursor, vscode.

```
icore mcp config <client> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--allow-destructive` | bool |  | also enable destructive tools (bulk decisions, cancel, reject/merge/split); implies --allow-write |
| `--allow-write` | bool |  | enable write tools (start runs, test connectors, record decisions) |
| `--name` | string | `icore` | the server name in the client's configuration |

Examples:

```sh
icore mcp config claude-desktop
icore mcp config cursor --allow-write
```

`--json` output: [mcp_config.schema.json](json/mcp_config.schema.json)

### icore mcp install

Add icore's MCP server to a client's configuration

Add icore's MCP server to an MCP client, for your user account:

  claude-code     runs: claude mcp add --scope user --transport stdio icore -- icore mcp serve
  claude-desktop  adds mcpServers.icore to claude_desktop_config.json
  codex           adds [mcp_servers.icore] to ~/.codex/config.toml

The other servers in a configuration file are kept as they are; the file is
backed up first (<file>.bak-<time>). An existing "icore" entry that differs is
replaced only with --force. Restart the client afterwards. For Cursor and VS Code
print the snippet with icore mcp config <client>.

```
icore mcp install <client> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--allow-destructive` | bool |  | also enable destructive tools (bulk decisions, cancel, reject/merge/split); implies --allow-write |
| `--allow-write` | bool |  | enable write tools (start runs, test connectors, record decisions) |
| `--dry-run` | bool |  | show what would change without changing it |
| `--force` | bool |  | replace an existing entry with the same name |
| `--name` | string | `icore` | the server name in the client's configuration |

Examples:

```sh
icore mcp install claude-code
icore mcp install claude-desktop --allow-write --dry-run
```

`--json` output: [mcp_install.schema.json](json/mcp_install.schema.json)

### icore mcp serve

Serve MCP on stdio (or local HTTP)

Serve MCP. By default it speaks MCP on stdin/stdout, which is how MCP clients
(Claude Code, Claude Desktop, Cursor, VS Code, Codex) start it; logs go to stderr.

--http serves the streamable HTTP transport on a loopback address only
(127.0.0.1 or ::1). Every request needs "Authorization: Bearer <token>": the
token is ICORE_MCP_TOKEN (at least 32 characters) or a random one, which is
written at start to an owner-only file in the state folder (named on stderr).
Requests that carry an Origin header (browsers) are refused.

Sign in first (icore auth login); the server uses the selected profile's
credential and refreshes it as needed. A project's .icore.toml is ignored: pass
--profile and --domain explicitly.

Guards that do not rely on the agent: destructive calls are confirmed by you in
the client's confirmation prompt (a client that cannot show one cannot make them);
write calls are limited to --write-limit per 10 minutes; with --domain, objects
outside those domains are refused; results are cleaned of invisible characters
and token-shaped strings and capped at 512 KiB. Write calls are logged to stderr
and sent with the user agent "icore-cli/<version> (mcp)"; notes are prefixed
"[via icore mcp]".

```
icore mcp serve [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--allow-destructive` | bool |  | also enable destructive tools (bulk decisions, cancel, reject/merge/split); implies --allow-write |
| `--allow-write` | bool |  | enable write tools (start runs, test connectors, record decisions) |
| `--http` | string |  | serve streamable HTTP on this loopback address (e.g. 127.0.0.1:8765) instead of stdio |
| `--log-file` | string |  | also append the server's log lines (clients, write calls) to this file |
| `--write-limit` | int | `30` | at most this many write calls per 10 minutes |

Examples:

```sh
icore mcp serve
icore mcp serve --allow-write --profile prod
icore mcp serve --http 127.0.0.1:8765
```

No `--json` result: stdout carries the MCP protocol (JSON-RPC), not a result.

### icore mcp tools

List the MCP tools and which ones a server would enable

List every MCP tool icore offers, its tier (read, write, destructive) and
whether a server started with the same flags would enable it. --json adds each
tool's input and output JSON Schema.

```
icore mcp tools [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--allow-destructive` | bool |  | also enable destructive tools (bulk decisions, cancel, reject/merge/split); implies --allow-write |
| `--allow-write` | bool |  | enable write tools (start runs, test connectors, record decisions) |

Examples:

```sh
icore mcp tools
icore mcp tools --allow-write --json
```

`--json` output: [mcp_tools.schema.json](json/mcp_tools.schema.json)

## metrics

### icore metrics

Show iCORE's dashboard metrics

Show the metrics on iCORE's dashboard, as iCORE computes them (real data
only; eval and demo rows are left out). Metrics: kpi-records, kpi-gold, sources, match-status, activity, resolution, origin-summary.

```
icore metrics [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--metric` | stringSlice |  | metric to show (repeatable; default: kpi-records, kpi-gold, match-status, origin-summary) |

Examples:

```sh
icore metrics
icore metrics --metric kpi-gold --metric match-status --json
```

`--json` output: [metrics.schema.json](json/metrics.schema.json)

## pair

### icore pair get

Show a pair: both records side by side and its decision history

```
icore pair get <pair-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--run` | string |  | the run whose queue holds the pair |

Examples:

```sh
icore pair get CRM-0061::CRM-0062 --run 5d5f7bef-...
icore pair get CRM-0061::CRM-0062 --run 5d5f7bef-... --json
```

`--json` output: [pair_get.schema.json](json/pair_get.schema.json)

### icore pair list

List match pairs

```
icore pair list [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--all` | bool |  | return every item (ignores --limit and --page) |
| `--category` | string |  | possible, auto, no_match or all |
| `--connector` | string |  | pairs from this connector |
| `--entity` | string |  | pairs of this master entity |
| `--limit` | int | `25` | maximum number of items to return |
| `--max-confidence` | float |  | highest confidence (0-1) |
| `--min-confidence` | float |  | lowest confidence (0-1) |
| `--order` | string |  | asc or desc |
| `--origin` | string |  | real, eval, demo or all |
| `--page` | int | `1` | page number (pages are --limit items long) |
| `--run` | string |  | pairs of this pipeline run (default: iCORE's current scope) |
| `--sample` | string |  | spot_check or audit draws only |
| `--search` | string |  | text search on record names |
| `--sort` | string |  | sort field (e.g. confidence, matchedAt) |
| `--status` | string |  | pending, or a decision: confirmed, rejected, merged, split, deferred, skipped |

Examples:

```sh
icore pair list --category possible --limit 50
icore pair list --run 5d5f7bef-... --status pending --min-confidence 0.7
icore pair list --origin eval --all -o jsonl
```

`--json` output: [pair_list.schema.json](json/pair_list.schema.json)

### icore pair resolve

Record a steward decision on a pair

Record a decision on a pair: confirmed, rejected, merged, split, deferred or
skipped. iCORE keeps every decision (append-only); the latest one counts. Undo
your own latest decision with icore pair undo. rejected, merged and split can
change which records share a master, so they ask for confirmation (--yes in
scripts). Requires the Admin or Steward role.

Not retried automatically: each call appends a decision.

```
icore pair resolve <pair-id> --decision <decision> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--decision` | string |  | confirmed, rejected, merged, split, deferred, skipped (required) |
| `--dry-run` | bool |  | validate and show the request without sending it |
| `--notes` | string |  | why (kept with the decision) |
| `--queue-item` | string |  | the queue item id (from pair list --json) |
| `--run` | string |  | the run whose queue holds the pair |

Examples:

```sh
icore pair resolve CRM-0061::CRM-0062 --decision confirmed --run 5d5f7bef-...
icore pair resolve CRM-0061::CRM-0062 --decision rejected --notes "different NPI" --dry-run
```

`--json` output: [pair_resolve.schema.json](json/pair_resolve.schema.json)

### icore pair undo

Undo your latest decision on a pair

Undo your own latest decision on a pair. iCORE appends a row that restores the
previous decision; nothing is deleted. Exits 5 when the decision is no longer
the latest. Requires the Admin or Steward role.

```
icore pair undo <pair-id> --decision-id <id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--decision-id` | string |  | the decision to undo (required) |
| `--dry-run` | bool |  | show the request without sending it |
| `--queue-item` | string |  | the queue item id |
| `--run` | string |  | the run whose queue holds the pair |

Examples:

```sh
icore pair undo CRM-0061::CRM-0062 --decision-id 4be1... --run 5d5f7bef-...
icore pair undo CRM-0061::CRM-0062 --decision-id 4be1... --run 5d5f7bef-... --dry-run
```

`--json` output: [pair_undo.schema.json](json/pair_undo.schema.json)

### icore pair verdict

Show the AI verdict stored for a pair

Show the AI verdict iCORE recorded for a pair (it does not call a model).

```
icore pair verdict <pair-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--run` | string |  | the run whose queue holds the pair |

Examples:

```sh
icore pair verdict CRM-0061::CRM-0062 --run 5d5f7bef-...
icore pair verdict CRM-0061::CRM-0062 --run 5d5f7bef-... --json
```

`--json` output: [pair_verdict.schema.json](json/pair_verdict.schema.json)

## review

### icore review bulk

Apply one decision to every pair matching filters

Apply one decision to every pair that matches the filters (at most 10,000).
icore first asks iCORE for a preview (a real server-side dry run), shows the
count, asks for confirmation, then applies it only if the count is unchanged.
--dry-run stops after the preview. A scope is required: --run, --entity,
--connector or --queue-items. Undo with icore review bulk-undo <request-id>.
Requires the Admin or Steward role.

```
icore review bulk --decision <decision> <filters> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--category` | string |  | possible, auto, no_match or all |
| `--connector` | string |  | pairs from this connector |
| `--decision` | string |  | confirmed, rejected, merged, split, deferred, skipped (required) |
| `--dry-run` | bool |  | preview the count on the server; write nothing |
| `--entity` | string |  | pairs of this master entity |
| `--max-confidence` | float |  | highest confidence (0-1) |
| `--min-confidence` | float |  | lowest confidence (0-1) |
| `--notes` | string |  | why (kept with each decision) |
| `--origin` | string |  | real, eval, demo or all |
| `--queue-items` | stringSlice |  | these queue items only (at most 1000) |
| `--run` | string |  | pairs of this pipeline run (default: iCORE's current scope) |
| `--sample` | string |  | spot_check or audit draws only |
| `--search` | string |  | text search on record names |
| `--status` | string |  | pending, or a decision: confirmed, rejected, merged, split, deferred, skipped |

Examples:

```sh
icore review bulk --run 5d5f7bef-... --category possible --max-confidence 0.6 --decision rejected --dry-run
icore review bulk --run 5d5f7bef-... --category auto --decision confirmed --yes --json
```

`--json` output: [review_bulk.schema.json](json/review_bulk.schema.json)

### icore review bulk-undo

Undo a bulk decision

Undo the decisions written by one bulk apply that are still the latest. Pass the
same scope the apply used (--run, --entity, --connector or --queue-items).
Requires the Admin or Steward role.

```
icore review bulk-undo <request-id> <scope> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--connector` | string |  | the connector the apply was scoped to |
| `--dry-run` | bool |  | show the request without sending it |
| `--entity` | string |  | the entity the apply was scoped to |
| `--queue-items` | stringSlice |  | the queue items the apply was scoped to |
| `--run` | string |  | the run the apply was scoped to |

Examples:

```sh
icore review bulk-undo 0380aff0-... --run 5d5f7bef-...
icore review bulk-undo 0380aff0-... --queue-items q1,q2 --yes --json
```

`--json` output: [review_bulk-undo.schema.json](json/review_bulk-undo.schema.json)

### icore review stats

Count pairs in the review queue by category and decision

```
icore review stats [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--category` | string |  | possible, auto, no_match or all |
| `--connector` | string |  | pairs from this connector |
| `--entity` | string |  | pairs of this master entity |
| `--max-confidence` | float |  | highest confidence (0-1) |
| `--min-confidence` | float |  | lowest confidence (0-1) |
| `--origin` | string |  | real, eval, demo or all |
| `--run` | string |  | pairs of this pipeline run (default: iCORE's current scope) |
| `--sample` | string |  | spot_check or audit draws only |
| `--search` | string |  | text search on record names |
| `--status` | string |  | pending, or a decision: confirmed, rejected, merged, split, deferred, skipped |

Examples:

```sh
icore review stats
icore review stats --run 5d5f7bef-... --json
```

`--json` output: [review_stats.schema.json](json/review_stats.schema.json)

## run

### icore run cancel

Cancel a run

Cancel a running pipeline: iCORE stops the Databricks job and marks the run
cancelled. Cancelling a finished run changes nothing. Asks for confirmation in
a terminal; scripts must pass --yes. Requires the Admin or Developer role.

```
icore run cancel <run-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--dry-run` | bool |  | show the request without sending it |

Examples:

```sh
icore run cancel 796b1ab4-2f95-48cb-ac00-493216a9600b
icore run cancel 796b1ab4-... --yes --json
```

`--json` output: [run_cancel.schema.json](json/run_cancel.schema.json)

### icore run get

Show a run and its stages

```
icore run get <run-id>
```

Examples:

```sh
icore run get 796b1ab4-2f95-48cb-ac00-493216a9600b
icore run get 796b1ab4-2f95-48cb-ac00-493216a9600b --json
```

`--json` output: [run_get.schema.json](json/run_get.schema.json)

### icore run list

List pipeline runs, newest first

```
icore run list [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--all` | bool |  | return every item (ignores --limit and --page) |
| `--entity` | string |  | only runs of this master entity |
| `--limit` | int | `25` | maximum number of items to return |
| `--mine` | bool |  | only runs you started |
| `--origin` | string |  | real, eval, demo or all |
| `--page` | int | `1` | page number (pages are --limit items long) |
| `--status` | string |  | active, pending, running, succeeded, failed or cancelled |

Examples:

```sh
icore run list
icore run list --status failed --limit 50
icore run list --entity 92237bcf-... --origin eval --json
icore run list --all -o jsonl
```

`--json` output: [run_list.schema.json](json/run_list.schema.json)

### icore run logs

Show a run's log lines

Show the newest log lines of a run (up to 500), oldest first. --follow keeps
printing new lines until the run finishes; with -o jsonl each line is one JSON
object, which suits streaming into other tools.

```
icore run logs <run-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--follow` | bool |  | keep printing new lines until the run finishes |
| `--level` | string |  | only INFO, WARN or ERROR |
| `--limit` | int | `200` | newest lines to show (max 500); with --follow each poll reads the newest 500 |
| `--stage` | string |  | only this stage |

Examples:

```sh
icore run logs 796b1ab4-2f95-48cb-ac00-493216a9600b
icore run logs 796b1ab4-... --level ERROR
icore run logs 796b1ab4-... --follow -o jsonl
```

`--json` output: [run_logs.schema.json](json/run_logs.schema.json)

### icore run start

Start a pipeline run

Start a pipeline run for a connector, or for a master entity across its
source mappings. Only one run per connector (or entity) can be active; starting
another exits 5 and names the active run.

With --wait, icore follows the run until it finishes and exits 0 only if it
succeeded; --json then prints the finished run, as icore run wait does (its
schema is run_wait.schema.json). Ctrl-C stops waiting; the run keeps going on
Databricks.

Not retried automatically (iCORE has no idempotency key). If the connection
drops, check with: icore run list --mine --status active
Requires the Admin or Developer role.

```
icore run start --connector <id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--connector` | string |  | connector id (required) |
| `--dry-run` | bool |  | validate and show the request without sending it |
| `--entity` | string |  | run for this master entity |
| `--name` | string |  | a name for the run |
| `--source-mapping` | stringSlice |  | limit an entity run to these source mappings |
| `--stages` | stringSlice |  | stages to run (default all): ingestion,cleansing,profiling,entity_resolution,survivorship |
| `--timeout` | duration | `0s` | with --wait, give up waiting after this long (e.g. 45m); 0 = no limit |
| `--wait` | bool |  | wait until the run finishes |

Examples:

```sh
icore run start --connector 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
icore run start --connector 7ad82d6f-... --entity 92237bcf-... --wait
icore run start --connector 7ad82d6f-... --stages ingestion,cleansing --dry-run
```

`--json` output: [run_start.schema.json](json/run_start.schema.json)

### icore run wait

Wait for a run to finish

Follow a run until it succeeds, fails or is cancelled. Exits 0 if it
succeeded, 1 if it failed or was cancelled, 6 if --timeout passed first.
Ctrl-C stops waiting; the run keeps going.

```
icore run wait <run-id> [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--timeout` | duration | `0s` | give up waiting after this long (e.g. 45m); 0 = no limit |

Examples:

```sh
icore run wait 796b1ab4-2f95-48cb-ac00-493216a9600b
icore run wait 796b1ab4-... --timeout 30m --json
```

`--json` output: [run_wait.schema.json](json/run_wait.schema.json)

## schema

### icore schema

Describe every command, flag and output as JSON

Print a machine-readable description of icore: every command with its flags,
examples and the JSON Schema of its --json output, the global flags, exit codes,
environment variables, the error object and the MCP tools. Name a command to get
only that command.

--format llms prints a short llms.txt index; --format llms-full prints every
command's help as one plain-text document for language models; --format markdown
prints the command reference (docs/reference.md).

```
icore schema [command...] [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--format` | string | `json` | json, llms, llms-full or markdown (the command reference) |

Examples:

```sh
icore schema
icore schema run start
icore schema --format llms-full
```

`--json` output: [schema.schema.json](json/schema.schema.json)

## shell

### icore shell

Open the interactive session (what icore on its own opens)

Open icore's interactive session in this terminal: one continuous session where
you type commands into a prompt that stays put.

  /        every command in a menu, filtered as you type
  Tab      complete a command, flag, value or a real run, connector or entity id
  @        mention a run, connector or entity anywhere in a line
  ↑ Ctrl-R earlier commands; history is kept between sessions (owner-only file,
           lines that look like they carry a secret are never stored)

Session commands: /use run <id> pins an id that commands then get (--run, <run-id>),
/watch tells you when a run finishes while you carry on, /profile and /output
switch profile and output format, /context shows it all. Press ? for every key.

Each command runs exactly as it would on its own, in a child process with the
terminal, so output, confirmations and Ctrl-C behave the same. Ctrl-D or /exit
leaves. icore on its own opens the session on a terminal; scripts and pipes still
get the help.

```
icore shell
```

Examples:

```sh
icore
icore shell --profile staging
```

No `--json` result: an interactive session for a person at a terminal; scripts run single commands.

## skill

### icore skill install

Copy the icore skill into your agents' skill folders

Copy the icore SKILL.md into the personal skill folder of each agent found:

  claude   ~/.claude/skills/icore/SKILL.md   (when ~/.claude exists)
  agents   ~/.agents/skills/icore/SKILL.md   (when ~/.codex or ~/.agents exists;
           read by Codex and other agents that follow agentskills.io)

--target picks folders explicitly. A SKILL.md that icore did not write is
replaced only with --force. Run it again after icore upgrade to refresh the skill.

```
icore skill install [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--dry-run` | bool |  | show what would be written |
| `--force` | bool |  | replace a SKILL.md that icore did not write |
| `--target` | stringSlice |  | where to install: claude, agents (default: every agent found) |

Examples:

```sh
icore skill install
icore skill install --target claude --dry-run
```

`--json` output: [skill_install.schema.json](json/skill_install.schema.json)

### icore skill show

Print the icore SKILL.md

```
icore skill show
```

Examples:

```sh
icore skill show
icore skill show > SKILL.md
```

`--json` output: [skill_show.schema.json](json/skill_show.schema.json)

## uninstall

### icore uninstall

Remove icore, its credentials, configuration and saved state

Remove the icore binary (when it was installed with the install script or a
direct download), the credentials it stored in the OS keychain, its
configuration directory and its state directory.

Homebrew and npm installs keep their binary; icore prints the command that
removes it. Use --keep-config to keep your profiles for a later reinstall.

```
icore uninstall [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--keep-config` | bool |  | keep the configuration directory (profiles) |

Examples:

```sh
icore uninstall
icore uninstall --keep-config
icore uninstall --yes --json
```

`--json` output: [uninstall.schema.json](json/uninstall.schema.json)

## upgrade

### icore upgrade

Upgrade icore to the latest release

Download the latest (or a chosen) icore release, verify the Sigstore signature
of its checksums.txt (it must come from this project's release workflow and be in
the public transparency log), check the archive's SHA-256 against it, and replace
this binary in place. Nothing changes unless every check passes.

Installs made with Homebrew or npm must be upgraded with that tool instead;
icore tells you the right command.

```
icore upgrade [flags]
```

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `--allow-downgrade` | bool |  | allow installing a version older than the current one |
| `--dry-run` | bool |  | show what would be installed without changing anything |
| `--force` | bool |  | reinstall even when already on that version |
| `--version` | string |  | install this version instead of the latest (e.g. v0.2.0) |

Examples:

```sh
icore upgrade
icore upgrade --version v0.2.0
icore upgrade --dry-run --json
```

`--json` output: [upgrade.schema.json](json/upgrade.schema.json)

## version

### icore version

Print the icore version

Print the version, commit and build date of this icore binary.

```
icore version
```

Examples:

```sh
icore version
icore version --json
```

`--json` output: [version.schema.json](json/version.schema.json)

## Help topics

### icore help environment

Environment variables icore reads

```
Environment variables (flags win over these; these win over config files):

  ICORE_PROFILE            profile to use
  ICORE_APP_URL            iCORE app URL
  ICORE_HOST               Databricks workspace URL (sign-in)
  ICORE_DOMAINS            default domain scope, comma separated
  ICORE_OUTPUT             table, json, yaml or jsonl
  ICORE_CA_CERT            PEM file with extra CA certificates
  ICORE_OAUTH_CLIENT_ID    OAuth client for browser sign-in (default databricks-cli)

  ICORE_CLIENT_ID          service principal client id (CI sign-in)
  ICORE_CLIENT_SECRET      service principal secret (CI sign-in)
  ICORE_TOKEN              a Databricks OAuth access token to use as is

  ICORE_CONFIG_DIR         override the config folder
  ICORE_STATE_DIR          override the state folder (update checks, fallback credentials)
  ICORE_CREDENTIAL_STORE   keychain or file (default: keychain, file if none)
  ICORE_NO_UPDATE_NOTIFIER set to 1 to turn off the "new version" notice
  ICORE_RELEASES_URL       mirror of the GitHub Releases layout (https only)
  ICORE_TELEMETRY          0 turns off every call icore makes on its own (the
                           release check); icore sends no telemetry at all
  ICORE_MCP_TOKEN          bearer token for icore mcp serve --http (32+ characters)

  NO_COLOR                 any value turns colour off
  HTTPS_PROXY / NO_PROXY   proxy settings, honoured for every request

icore sends no telemetry: no usage data, no crash reports, no identifiers. It
connects only to:
  - your iCORE app (every command that reads or writes iCORE)
  - your Databricks workspace (sign-in and token refresh)
  - GitHub Releases (github.com, and GitHub's download host it redirects to,
    or ICORE_RELEASES_URL): the once-a-day release check, icore doctor and
    icore upgrade
  - the Sigstore trust root (tuf-repo-cdn.sigstore.dev), only when icore upgrade
    verifies a release signature
The release check runs only on a terminal and never in CI. ICORE_TELEMETRY=0,
ICORE_NO_UPDATE_NOTIFIER=1 or "icore config set update_check false" turns it off.
All of these honour HTTPS_PROXY, NO_PROXY and --ca-cert / ICORE_CA_CERT.
```

### icore help exit-codes

What icore's exit codes mean

```
Exit codes (stable; a change is a breaking change):

  0    success
  1    general error; also a failed run (run wait / run start --wait) and a
       failed connection test (connector test)
  2    usage error: bad flag, argument or input, or confirmation needed
       (re-run with --yes when there is no terminal)
  3    authentication or permission: not signed in, token rejected, or your
       iCORE role does not allow it
  4    not found
  5    conflict: a run is already active, the bulk set changed since the
       preview, a decision is no longer the latest
  6    retryable: rate limited, iCORE or Databricks busy, the app not running,
       or a wait that hit --timeout
  7    network or TLS error
  130  interrupted (Ctrl-C)

With --json (or -o json/yaml/jsonl) errors are written to stderr as:
  {"error": {"code": "not_found", "exit_code": 4, "message": "...",
             "hint": "...", "retryable": false, "request_id": "..."}}
code is one of: error, usage, auth, not_found, conflict, retryable, network,
interrupted.
```

### icore help output

Output formats and the JSON contract

```
Output formats (--output/-o, or --json for -o json):

  table   aligned columns on a terminal; tab-separated with a header when piped
  json    one JSON document
  yaml    the same document as YAML
  jsonl   JSON Lines: one object per line. With --all, run, pair, golden and audit
          lists stream page by page; run logs --follow streams new lines as they
          arrive (it accepts only table or jsonl output)

-q/--quiet prints only ids, one per line (lists).

stdout carries only the result. Progress, hints, warnings and errors go to stderr,
so "icore ... --json | jq" receives only JSON. A stream (jsonl) that fails part way
stops early and icore exits non-zero: check the exit code (set -o pipefail).

The JSON contract:
  - field names are snake_case and stable; each command's JSON Schema is in
    docs/json of the icore repository
  - timestamps are ISO-8601 UTC ("2026-12-04T15:38:14.624Z"); values iCORE sends
    without a zone come from its SQL warehouse, whose session time zone is UTC
  - durations are numbers (duration_seconds, duration_ms)
  - string fields are never null; "" means not set. Numbers can be null
    when iCORE does not know them
  - lists are [] when empty, never null
  - data iCORE defines (record attributes, golden-record evidence, metric rows)
    is passed through as iCORE returns it

Stability: fields are only added in minor releases. Removing or renaming a
field, or changing its type, is announced as deprecated in the changelog at
least one minor release before it happens, and only lands in a release whose
changelog lists it under Breaking.

--verbose logs one line per request to stderr; --debug adds headers and bodies.
Redaction removes the Authorization and cookie headers, JWT and Databricks
token shapes, secret-looking query parameters and JSON fields, and leaves out
request bodies that carry a connector secret. It cannot recognise every secret
in free text, and --debug can show record data and identity headers from
iCORE: do not paste it where that data must not go.
```
