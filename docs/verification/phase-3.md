# Phase 3 verification: iCORE commands

Date: 2026-12-04. Build: `main` at v0.2.0 (local runs used the same code as `0.2.0-rc.1`).

**Live environment:** iCORE app `icore-7405615067070380.0.azure.databricksapps.com` through the Databricks Apps proxy, signed in as an Admin.

**Approved write scope:** eval data only. Every write was undone or cleaned up by the test itself.

**How to reproduce:** `ICORE_E2E_BIN=<built icore> ICORE_E2E_WRITES=connector,review,run,fullrun go test -tags e2e -v ./e2e/`. The tests run the **built binary**.

## End-to-end results (live)

| Command | Test | Result | Evidence |
|---|---|---|---|
| `connector list` (`--origin`, `--type`, `-q`, jsonl) | TestReadCommands | Pass | 58 eval connectors; no setting is secret-like or masked |
| `connector get` / missing id | TestReadCommands | Pass | eval smoke connector; a missing id exits 4 |
| `connector test` | TestConnectorTestOnEvalConnector | Pass | `success: true` on ER Smoke Test (mdm_eval) |
| `connector create` → `get` → `test` → `delete` | TestConnectorCreateTestDelete | Pass | temporary connector, token passed through `--secret-env` and never shown; `get` after delete exits 4; leftovers are swept by name prefix and tag |
| `run list` (`--origin`, `--limit`, `--page`, `-q`, `--limit 150` across server pages) | TestReadCommands | Pass | 3 / 2 / 150 items; page 2 differs from page 1 |
| `run get`, `run logs` | TestReadCommands | Pass | run detail with stages, and its log lines |
| `run start` → second start → `cancel` → `wait` | TestRunStartAndCancel | Pass | second start exits 5 (RUN_ALREADY_ACTIVE); after cancel, `wait` reports `cancelled` and exits 1 |
| `run start --wait` (full pipeline) | TestRunFullSmokeWithWait | Pass | run `6c1acd83`: ingestion 54s, cleansing 1m33s, profiling 46s, entity_resolution 5m46s, survivorship 5m22s; 155 records in, 1,425 out; exit 0 |
| `entity list/get` | TestReadCommands | Pass | 14 attributes in source order |
| `golden list/get/evidence` | TestReadCommands | Pass | evidence pack `goldenRecordId` matches |
| `pair list/get/verdict` | TestReadCommands | Pass | stored verdict `POSSIBLE_MATCH 0.800` (er-llm) |
| `pair resolve` → `get` → `undo` → second undo | TestPairResolveAndUndo | Pass | pair shows `deferred`, then pending again; second undo exits 5 |
| `review stats` | TestReadCommands | Pass | run 5d5f7bef: 1,425 pairs |
| `review bulk --dry-run` | TestReadCommands | Pass | server preview of 10 pairs; nothing written |
| `review bulk` (no `--yes`) → apply → `bulk-undo` | TestReviewBulkApplyAndUndo | Pass | without `--yes` exits 2; apply writes 2; undo reverts 2; both pairs pending again |
| `metrics` | TestReadCommands | Pass | kpi-records 102,512; kpi-gold, match-status and origin-summary present |
| `audit list`, `audit export --file -` | TestReadCommands | Pass | CSV header present |
| `domain list` | TestReadCommands | Pass | 6 domains |
| `auth status`, `doctor` | TestIdentity | Pass | no failed checks |

## Offline tests (CI on Linux, macOS and Windows)

- **API mapping:** secrets stripped from connector output at any depth and under any spelling; runs with string or null numbers; durations; stable `[]` in place of `null`.
- **Paging:** 230 items across 3 pages; a limit of 150 takes 2 calls; a server that never ends a list stops at the 1M-item cap; an empty page ends a list.
- **Dry runs:** none of the 7 `--dry-run` paths sends a write.
- **Connector secrets:** taken only from `--secret-env` or `--secret-stdin`, never echoed. Specs containing a secret, an unknown field or trailing data are refused.
- **Output:** `-q` prints ids only; piped tables are TSV with a header; jsonl gives one object per line; errors go to stderr as JSON with exit 4.
- **Validation:** bad limits, pages, statuses, confidences, dates and log limits all exit 2.
- **Safety rules:**
  - `review bulk` needs `--category`, `--status` or `--queue-items`, and refuses two domains
  - `rejected`, `merged` and `split` decisions need `--yes` in scripts
  - empty, `.` and `..` ids are refused
- **Reliability:** `run wait` survives two failed status checks in a row.
- **Help:** golden `--help` files for all 52 commands; every command has a summary and at least 2 examples.

## Security review

An independent reviewer read the new code without seeing my conclusions. Every finding was fixed and has a regression test.

| Finding | Fix |
|---|---|
| Secret filtering differed between create and get, and missed `api_key`, `private_key`, `pwd`, nested keys and partly masked values | One `IsSecretKey` rule (normalised spelling) for spec input and output; nested maps scanned; any value containing `•` dropped; secret redacted from server error text |
| Server strings could reach the terminal raw (log lines, spinner, hints, headers, `-q`); newlines could forge TSV rows | `oneLine`/`Printable` on every terminal path; newlines replaced in piped tables |
| `review bulk --yes` could be wider than meant | category, status or queue items required; scope printed before the prompt; domain sent; superseding decisions called out |
| `--all` could loop forever; `--page` silently resized | 1M-item / 20k-page cap; empty page stops; `--page` with `--limit` above the maximum is an error |
| `run wait` / `logs --follow` died on one failed poll | up to 6 failed checks in a row are tolerated; log polling failures are warned; memory is bounded |
| `audit export` overwrote files and followed links; truncation went unnoticed | `--force` needed to overwrite; temp file + rename at 0600; links refused; bodies over 64 MiB are an error, not truncated |
| Spec reading truncated silently and ignored trailing data | a spec over 1 MiB is an error; JSON must end; one YAML document only, decoded strictly into typed fields |
| Multi-line secrets (BigQuery keys) were rejected | `--secret-stdin` and `--secret-env` accept them |
| Ids `.`, `..` and empty could change the endpoint; dry-run paths were unescaped | `checkID`; dry-run prints the escaped path |
| Spinner data race | mutex |
| E2E: writes trusted the server's `--origin eval` filter | every pair written to must be `origin == eval`; fixtures are checked before runs start; an unexpected second run is cancelled; a leftover sweep was added |

Static analysis (staticcheck on Linux, macOS and Windows; gosec) is clean.

## Performance

Median start-up over 30 runs on Windows 11 is 41–45 ms (`version`, `--help`, `run --help`), against the 150 ms target.

The stripped binary is 21.3 MB, up from 9.4 MB. The increase is the in-process Sigstore verification that `icore upgrade` uses.

## Not covered by live tests

- `connector create` for non-Databricks types: same code path, but there is no test source system in the workspace. The request shape is unit-tested against iCORE's schemas.
- `review bulk` on a whole category: only `--queue-items` scoping was applied live. Category scoping was exercised live only through `--dry-run`, the server's own preview.
- `run logs --follow`: the follow loop and its failure tolerance are unit-tested. Live, only `run logs` was run.
