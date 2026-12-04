# Security

## Reporting a vulnerability

Please report it privately, not in a public issue: use [GitHub's private vulnerability reporting](https://github.com/nirmal-ilink/icore-cli/security/advisories/new) for this repository. Include the icore version (`icore version`), your OS, and the steps to reproduce. Leave out tokens, secrets and customer data.

You will get an acknowledgement, and a fix or a plan, as soon as the report has been assessed. Fixes ship in a new release, with the advisory linked from the [changelog](CHANGELOG.md).

## Supported versions

Security fixes go to the latest release. Upgrade with `icore upgrade`, or your package manager. See [docs/versioning.md](docs/versioning.md).

## How icore protects you

**Credentials**
- **Sign-in:** Databricks OAuth with PKCE. No secret lives on your machine for an interactive sign-in.
- **Storage:** sign-ins are kept in the OS keychain, or in an owner-only file when there is no keychain. Each is tied to the app it was made for.
- **Where tokens go:** only to Databricks Apps hosts in the token's own workspace (Azure), over https, with redirects not followed.
- **Project files:** a cloned repository's `.icore.toml` cannot change where tokens go.
- **Connector secrets:** taken from a prompt, stdin or an environment variable, never from a flag or a file, and never shown.

**Network**
- TLS verification cannot be turned off.
- `--ca-cert` and `HTTPS_PROXY` cover every connection.

**Logs and privacy**
- `--debug` removes tokens, secrets, email addresses and record values.
- No telemetry. `ICORE_TELEMETRY=0` also stops the release check.

**Releases**
- Releases are signed with Sigstore and have SBOMs and build provenance.
- `icore upgrade` verifies the signature and the signer identity before replacing itself.
- Release tags must be on `main` and pass gosec, govulncheck and gitleaks, and the release needs a maintainer's approval.

**AI agents (MCP)**
- **Tool tiers:** read-only by default. Write and destructive tools need flags you pass when you start the server.
- **Destructive calls:** each one needs your yes in the client's confirmation prompt. An agent cannot approve its own call.
- **Limits and scope:** writes are rate-limited, `--domain` is enforced on every object, and connector create and delete are never offered.
- **Results:** cleaned of hidden characters and secrets, and size-capped.

Independent security reviews were run on each part of the tool. Their findings and the fixes are recorded in [docs/verification](docs/verification/).
