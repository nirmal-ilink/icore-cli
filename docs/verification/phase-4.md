# Phase 4 verification: output, errors and exit codes

Date: 2026-12-04. Build: `main` at v0.3.0 (local runs used the same code as `0.3.0-rc.2`).

## Requirements and evidence

| Requirement | How it is met | Evidence |
|---|---|---|
| stdout only the result; progress, hints and warnings on stderr | All commands print results through `App.print`; hints, spinner, warnings and errors go to stderr | golden tests (`error_not_found`: stdout empty, error on stderr); live `--debug` and `--verbose` write only to stderr |
| Tables on a terminal, parseable output when piped | Aligned table on a terminal; tab-separated with a header when piped; newlines and tabs in cells replaced | `TestQuietAndPipedTableOutput`; live `connector list` piped |
| Stable, documented JSON with ISO-8601 timestamps and numeric durations | One named Go type per command (`outputContract`); JSON Schemas generated into `docs/json`; every timestamp normalised to `YYYY-MM-DDTHH:MM:SS.mmmZ` (warehouse session time zone confirmed `Etc/UTC`); `duration_seconds`/`duration_ms` | `TestEveryCommandHasAnOutputContract`, `TestJSONSchemasUpToDate` (44 schemas), `TestJSONOutputGolden` (19 golden outputs), `TestISOTime` |
| JSON Lines for streaming | `-o jsonl`; `--all` streams run/pair/golden/audit lists page by page; `run logs --follow` streams | live `run list --all -o jsonl`: 472 lines, each a JSON object; `TestStreamStopsOnRepeatedPage` |
| Documented exit codes | 0/1/2/3/4/5/6/7 and 130, in `icore help exit-codes` and the README | golden help; E2E checks exit 2, 3, 4, 5 and 1 live |
| Structured JSON errors | `{"error":{"code","exit_code","message","hint","retryable","request_id"}}` on stderr in json, yaml and jsonl modes; schema `error.schema.json` | golden `error_not_found`; `TestBadFlagIsUsageErrorAsJSON` |
| Retries with backoff, jitter and Retry-After | Safe requests only (GET and server-idempotent actions); `run wait` survives brief outages | `TestGETRetriesOn503ThenSucceeds`, `TestPOSTIsNeverRetried`, `TestBackoffHonoursRetryAfterAndCap`, `TestRunWaitSurvivesTransientErrors` |
| Idempotency keys on creates | **Not available**: iCORE has no idempotency key support, so creates, starts, resolves and bulk applies are never retried automatically | documented in README "No blind retries" |
| `--no-color` / `NO_COLOR` | Colour only on terminals; off with `--no-color`, `NO_COLOR` or `TERM=dumb`; Windows console mode is enabled only if supported and restored on exit; status colour only in status columns | `TestRenderTableAlignsAroundColour`, `TestNoColorWhenNotATerminalOrDisabled` |
| `--verbose` and `--debug` with secrets removed | `--verbose`: one line per request. `--debug`: headers (Authorization and cookies `[REDACTED]`) and truncated bodies through `redact`; bodies of requests that carry a connector secret are omitted | live: real token found 0 times in `--debug` output; `TestDebugLogsRedactCredentials`, `TestSensitiveBodyNeverLogged`, `TestTextScrubsSecretQueryAndFormParams`, `TestJSONScrubsNamedValuesAndJSONInStrings` |

## Security review

An independent reviewer read the Phase 4 code. Every finding was fixed:

| Finding | Fix |
|---|---|
| Header values and network-error lines could show secret query parameters; the parameter list was short | One rule in `redact.Text`: any parameter name the secret rule matches, plus `code`, `sig`, `id_token`, `X-Amz-*`, wherever it appears in the text |
| Secrets under neutral keys (`{"name":"password","value":…}`), JSON inside strings, connector secrets with unusual names | Name/value pairs and JSON inside strings are scrubbed; connector create and test bodies are never logged |
| Server error text shown without token scrubbing | `redact.Text` applied to every server message |
| Invisible Unicode (bidi overrides, zero-width, line separators) and tabs in terminal tables | Dropped by `Printable`; tabs replaced in terminal tables |
| Status colouring of data columns; spinner on terminals without ANSI; Windows console mode left changed | Colour only in status columns; spinner only where ANSI works; console mode restored on exit |
| Servers repeating a page in `--all` streams | Stops with an error after detecting a repeated page |
| `--follow` with json or yaml; JSON Lines HTML escaping; `--follow` de-duplication at millisecond precision | `--follow` accepts table or jsonl only; consistent encoder; de-duplication on the raw server timestamp |
| Docs overstated "no telemetry", redaction and streaming | Text corrected: the GitHub release check is named, redaction limits are spelled out, streaming commands are listed, and readers are told to check exit codes on streams |

Tests pass on Windows (local) and in CI on Linux, macOS and Windows. staticcheck (Linux, macOS, Windows) and gosec are clean.

## Live end-to-end

`TestIdentity`, `TestReadCommands`, `TestConnectorTestOnEvalConnector`, `TestConnectorCreateTestDelete`, `TestPairResolveAndUndo`, `TestReviewBulkApplyAndUndo` and `TestRunStartAndCancel` all **pass** against the live iCORE app on the Phase 4 build (167 s, eval data, all writes undone).
