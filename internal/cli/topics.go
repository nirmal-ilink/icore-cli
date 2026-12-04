package cli

import "github.com/spf13/cobra"

// Help topics: `icore help <topic>`. Commands without Run are listed by cobra under
// "Additional help topics".

func newHelpTopics() []*cobra.Command {
	return []*cobra.Command{
		{
			Use:   "exit-codes",
			Short: "What icore's exit codes mean",
			Long: `Exit codes (stable; a change is a breaking change):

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
interrupted.`,
		},
		{
			Use:   "environment",
			Short: "Environment variables icore reads",
			Long: `Environment variables (flags win over these; these win over config files):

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
All of these honour HTTPS_PROXY, NO_PROXY and --ca-cert / ICORE_CA_CERT.`,
		},
		{
			Use:   "output",
			Short: "Output formats and the JSON contract",
			Long: `Output formats (--output/-o, or --json for -o json):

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
iCORE: do not paste it where that data must not go.`,
		},
	}
}
