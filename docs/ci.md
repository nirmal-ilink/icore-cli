# icore in CI and automation

In CI, icore signs in as a Databricks **service principal** from environment variables. Nothing is stored, nothing is prompted, and the release notice is off. Every command takes `--json` and exits with a [documented code](reference.md#exit-codes), so a pipeline can gate on the result.

## 1. Set up the service principal (once)

A Databricks workspace admin creates a service principal and gives it:

1. the **`workspace-access`** entitlement (without it, the Databricks Apps proxy answers 401)
2. **CAN USE** on the iCORE Databricks App
3. an iCORE role. An iCORE Admin adds it to the users list; the identity is the service principal's **application id**, which Databricks forwards as its email. Use **Developer** to start runs and **Steward** to record review decisions. Give no more than the job needs.

Then create an OAuth secret for the service principal (Databricks: *Settings > Identity and access > Service principals > Secrets*). It is shown once. Store it in your CI's secret store, never in the repository. Secrets expire, so note the date and plan the rotation.

## 2. Configure the job

| Variable | Value | Secret? |
|---|---|---|
| `ICORE_CLIENT_ID` | the service principal's application id | no |
| `ICORE_CLIENT_SECRET` | its OAuth secret | **yes** |
| `ICORE_APP_URL` | `https://icore-<workspace-id>.<n>.azure.databricksapps.com` | no |
| `ICORE_HOST` | `https://adb-<workspace-id>.<n>.azuredatabricks.net` | no |

Behind a TLS-inspecting proxy, also set `HTTPS_PROXY` and `ICORE_CA_CERT` (a PEM file).

## 3. GitHub Actions

```yaml
name: nightly-resolution

on:
  schedule:
    - cron: "0 2 * * *"
  workflow_dispatch:

permissions:
  contents: read

jobs:
  resolve:
    runs-on: ubuntu-latest
    environment: icore            # holds the secret; add required reviewers if you like
    env:
      ICORE_CLIENT_ID: ${{ vars.ICORE_CLIENT_ID }}
      ICORE_APP_URL: ${{ vars.ICORE_APP_URL }}
      ICORE_HOST: ${{ vars.ICORE_HOST }}
      ICORE_VERSION: v0.6.0       # pin the CLI; bump it deliberately
    steps:
      - name: Install icore
        run: |
          set -o pipefail
          curl -fsSL "https://github.com/nirmal-ilink/icore-cli/releases/download/$ICORE_VERSION/install.sh" | sh -s -- --version "$ICORE_VERSION"
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"

      - name: Check the sign-in
        env:
          ICORE_CLIENT_SECRET: ${{ secrets.ICORE_CLIENT_SECRET }}
        run: icore auth status --json

      - name: Run the pipeline and wait
        env:
          ICORE_CLIENT_SECRET: ${{ secrets.ICORE_CLIENT_SECRET }}
        run: |
          icore run start --connector "${{ vars.ICORE_CONNECTOR }}" --entity "${{ vars.ICORE_ENTITY }}" \
            --wait --timeout 90m --json > run.json
          # exit 0 = succeeded, 1 = the run failed, 5 = a run is already active, 6 = timed out

      - name: Summarise the review queue
        env:
          ICORE_CLIENT_SECRET: ${{ secrets.ICORE_CLIENT_SECRET }}
        run: |
          run_id="$(python3 -c 'import json; print(json.load(open("run.json"))["id"])')"
          icore review stats --run "$run_id" --json | tee stats.json
          echo "### iCORE run $run_id" >> "$GITHUB_STEP_SUMMARY"
          python3 -c 'import json; s=json.load(open("stats.json")); print(f"{s[\"total_pairs\"]} pairs, {s[\"by_category\"].get(\"possible\", 0)} for review")' >> "$GITHUB_STEP_SUMMARY"
```

The secret is given only to the steps that run icore, not to the install step. The same pattern (install with the published script, then real commands as a service principal) runs on clean Linux, macOS and Windows runners after every icore release; see `.github/workflows/install-test.yml` (job `live-command`).

On Windows runners, install with PowerShell:

```powershell
& ([scriptblock]::Create((irm "https://github.com/nirmal-ilink/icore-cli/releases/download/$env:ICORE_VERSION/install.ps1"))) -Version $env:ICORE_VERSION -NoModifyPath
"$env:LOCALAPPDATA\Programs\icore" | Out-File -Append -Encoding utf8 $env:GITHUB_PATH
```

## 4. GitLab CI and Azure Pipelines

The steps are the same: put the four variables in the CI's settings, with the secret masked and protected, then install and run.

```yaml
# .gitlab-ci.yml
resolve:
  image: ubuntu:24.04
  variables:
    ICORE_VERSION: v0.6.0
  before_script:
    - apt-get update -qq && apt-get install -y -qq curl ca-certificates python3
    - curl -fsSL "https://github.com/nirmal-ilink/icore-cli/releases/download/$ICORE_VERSION/install.sh" | sh -s -- --version "$ICORE_VERSION"
    - export PATH="$HOME/.local/bin:$PATH"
  script:
    - icore auth status --json
    - icore run start --connector "$ICORE_CONNECTOR" --entity "$ICORE_ENTITY" --wait --timeout 90m --json
```

```yaml
# azure-pipelines.yml
steps:
  - script: |
      curl -fsSL "https://github.com/nirmal-ilink/icore-cli/releases/download/v0.6.0/install.sh" | sh -s -- --version v0.6.0
      export PATH="$HOME/.local/bin:$PATH"
      icore run start --connector "$(ICORE_CONNECTOR)" --entity "$(ICORE_ENTITY)" --wait --timeout 90m --json
    env:
      ICORE_CLIENT_ID: $(ICORE_CLIENT_ID)
      ICORE_CLIENT_SECRET: $(ICORE_CLIENT_SECRET)   # a secret pipeline variable
      ICORE_APP_URL: $(ICORE_APP_URL)
      ICORE_HOST: $(ICORE_HOST)
```

## Rules that keep automation safe

- **Pin the version** (`--version vX.Y.Z`), and read the [changelog](../CHANGELOG.md) before bumping. See [versioning.md](versioning.md) for what may change.
- **Parse `--json`, gate on exit codes.** Errors are JSON on stderr. Code `6` (`retryable`) is the only one worth retrying, after a pause.
- **Never retry a write blindly.** `run start`, `connector create`, `pair resolve` and `review bulk` are not idempotent. After a lost connection, check first, for example with `icore run list --mine --status active --json`.
- **Destructive commands need `--yes` without a terminal.** Add it only to steps that should make that change.
- **Scope the role.** A service principal with Developer can start and cancel runs but cannot record review decisions. Steward is the reverse.
- **Keep the secret out of logs.** icore never prints it, and `--debug` removes tokens and secrets. Don't `echo` the variable yourself, and don't run `icore auth token` in a pipeline that publishes its logs.
- **Rotate the secret** before it expires. Update the CI secret, then delete the old one in Databricks.
