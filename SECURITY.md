# Security policy

## Reporting a vulnerability

Please **do not open a public issue** for security problems.

Report privately through GitHub:
[Report a vulnerability](https://github.com/Synapsoft/ai-data-foundry-cli/security/advisories/new)
(the repository's **Security** tab → **Report a vulnerability**).

Include what you can of the following:

- The affected component (`aidf` CLI, `aidf mcp`, the Claude Code / Codex plugin, or the install instructions)
  and version (`aidf version --json`)
- Your OS and architecture
- Steps to reproduce, and the impact you observed or expect
- Whether the issue is already public or known to others

**Never include a real API key, credentials or customer documents** in a report. If a key may have been exposed,
revoke it in the AIDF console first.

We aim to acknowledge reports within a few business days, keep you updated while we investigate, and credit you in
the release notes once a fix ships unless you prefer to stay anonymous.

## Scope

In scope:

- Handling of API keys (environment, OS keyring, credentials file) and anything that could leak them
- Path handling when writing results (for example ZIP extraction / zip-slip, output directories)
- The self-update path (`aidf update`, release manifest and checksum verification)
- The MCP server, the agent skill, and the published install instructions (`packaging/install.md`)

Vulnerabilities in the AIDF service itself are not in this repository, but you may report them through the same
channel and we will route them to the right team.

## Supported versions

Security fixes are released for the latest version only. Update with `aidf update`.
