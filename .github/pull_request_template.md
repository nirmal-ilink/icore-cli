## What and why

<!-- One or two sentences: what changes for users, and why. -->

## Checklist

- [ ] `go vet ./...` and `go test ./...` pass
- [ ] Golden files and generated docs updated with `go test ./internal/cli -update`, and the diff reviewed
- [ ] Changes to commands, flags, exit codes, JSON fields or MCP tools follow docs/versioning.md and are in CHANGELOG.md
- [ ] New or changed behaviour has a unit test, and an end-to-end test when it talks to iCORE
- [ ] No token, secret or personal data in code, tests, logs or fixtures
