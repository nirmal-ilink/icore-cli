# icore JSON output contract

Each `*.schema.json` file here is the JSON Schema (draft 2020-12) of one command's `--json` output. They are generated from the Go types that produce the output, so they can't drift:
- `go test ./internal/cli -run Schemas` fails when a type changes and its schema here doesn't.
- The golden files in `internal/cli/testdata/json` pin the exact output of the read commands.

[`index.json`](index.json) maps each command to its schema file. Two entries aren't commands:
- `error.schema.json`: the shape of every error written to stderr in machine mode.
- `dry_run.schema.json`: what any `--dry-run` prints.

## Rules

- Field names are `snake_case`.
- Timestamps are ISO-8601 UTC with milliseconds, for example `2026-12-04T15:38:14.624Z`.
- Durations are numbers: `duration_seconds`, `duration_ms`.
- String fields are never `null`; `""` means not set.
- Numbers are `null` when iCORE doesn't know them (for example `records_in` of a stage that didn't run).
- Lists are `[]` when empty, never `null`.
- Data that iCORE defines is passed through as iCORE returns it and is marked "any JSON value" in the schemas. This covers record attributes, golden-record evidence, decision history and metric rows.
- With `-o jsonl`, a list command prints one element of its list type per line. `--all` streams page by page.
- `stdout` holds only the result. Errors, hints and progress go to `stderr`.

## Stability and deprecation

- Fields are only **added** in minor releases. Consumers should ignore fields they don't know.
- Removing or renaming a field, or changing its type, follows these steps:
  1. The change is announced as **Deprecated** in [CHANGELOG.md](../../CHANGELOG.md) at least one minor release ahead.
  2. It then lands in a release whose changelog lists it under **Breaking**.
- Exit codes and error `code` values follow the same rule (see `icore help exit-codes`).
- While the major version is 0, the deprecation notice is still given, but it can be one minor release long.
