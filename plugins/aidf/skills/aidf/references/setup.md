# Setup and compatibility

Check `aidf version --json`, then `aidf projects --json`. Reuse known context
within a session instead of running discovery before every command.

## Missing executable

Install the `aidf` binary separately using the AIDF release instructions.
Configure credentials after installation.

- https://github.com/Synapsoft/ai-data-foundry-cli/releases
- https://synapfoundry.ai/static/mcp/install.md

The installer installs the single `aidf` binary; its MCP server is the
`aidf mcp` subcommand, not a separate program. This skill drives the CLI; do not
register `aidf mcp` with the host to complete a task. Registering MCP is a
separate user choice covered by the install guides. Do not install the retired
`adf-mcp` binary or invent a binary URL. Download the appropriate aidf archive and verify it against
the release's checksums.txt using the platform's SHA-256 tool before execution.
Follow the published instructions for PATH and platform restrictions.
If the release is inaccessible, explain the missing access instead of requesting
the user's credentials in chat. Do not auto-upgrade an existing binary during a job.

## Authentication and target

Use existing credentials. The CLI and `aidf mcp` read `AIDF_API_KEY`, then
the OS keyring, then the 0600 credentials file (used where no keyring exists). Ask the user to run `aidf login`
in their own terminal when no key is configured; its terminal input is hidden.
For an existing secret source, stdin is supported; never put a literal key in argv.
Environment credentials override saved keys, including after login/logout.

Choose projects from `projects --json`: `projects[].id` is the project public ID.
Selection order is `--project` > `AIDF_DEFAULT_PROJECT_ID` > CLI config > the only
accessible project. Use explicit `--project` once resolved. If a user says a
project name and exactly one matches, use its ID without another question.

The server defaults to https://synapfoundry.ai. Preserve an explicit `--base-url`;
do not send a configured key to an unrelated host. For multiple AIDF deployments,
use separate `AIDF_STATE_DIR` directories: state keys contain file hash and
project ID, **not base URL**. Otherwise identical IDs can reuse another server's UUID.

## Version limits

The skill targets the aidf CLI with JSON schema 1. Workflow, test-run, trace and
node-output commands need aidf v0.3.0 or later; do not assume published v0.2.2
has these commands. See each installed command's `-h` before using unsupported
features. The connected AIDF server must also expose the matching workflow APIs.
A newer CLI does not prove the selected server supports the feature.

On unknown flags or missing endpoints, report the CLI/server mismatch and the
needed feature. Do not guess alternate internal endpoints or silently treat an
empty old-server response as proof that there is no work.
