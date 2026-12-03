# Using aidf in Claude Code

In Claude Code, the plugin runs `aidf` through the shell. Registering the MCP server gives you the same features as tool calls. You can use both at once. [Choosing what to connect](README.md#choosing-what-to-connect)

## Install aidf

Ask the agent:

```
Read https://synapfoundry.ai/static/mcp/install.md and install the aidf CLI
```

Manual installation steps are in the [CLI install guide](../cli.md#installation). After installing, check with `aidf version` in a terminal.

## Log in

Use an API key whose user has permissions in the target project: **All data access** to upload and run documents, and **Edit and run flows** to change workflows. Run these commands yourself in a terminal.

```sh
aidf login                    # enter the API key at the prompt (not echoed)
aidf projects                 # projects you own
aidf config set project <id>  # with several projects, or a project you joined, save a default
```

If you use a deployment other than the production server (`https://synapfoundry.ai`), first run `aidf config set base_url <url>`.
In a new project with no active flow, run `aidf flow use parse` once.

## Connect

### Skill

The skill ships inside `aidf`. If you installed the CLI above, install it right away.

```sh
aidf skill install --claude
```

`aidf update` also updates this skill. Open a new session after installing.

### Plugin

The plugin contains only the skill. It ships no key and no binary, so finish installing aidf and logging in first.
Add the marketplace from the Git URL or from a local checkout.

```sh
claude plugin marketplace add https://github.com/Synapsoft/ai-data-foundry-cli.git
claude plugin install aidf@synap-aidf
```

With a local checkout, pass its path instead of the URL (`claude plugin marketplace add /path/to/ai-data-foundry-cli`).
Either way, the plugin is installed from the release-only `releases` branch. That branch only advances after the matching CLI is published on the public mirror, so the plugin never gets ahead of the installed CLI.
Both commands default to the `user` scope, so the plugin is available in every project. To try it for one session without installing, start `claude --plugin-dir ./plugins/aidf` from a checkout.

### MCP server

The key is read from the `aidf login` store, so the registration contains no key. Register the absolute path of `aidf`.

macOS and Linux:

```sh
claude mcp add aidf --scope user -- "$(realpath "$(command -v aidf)")" mcp
```

Windows PowerShell:

```powershell
claude mcp add aidf --scope user -- (Get-Command aidf).Source mcp
```

Without `--scope user`, the server is registered for the current project only (`local`). To share it with your team, use `--scope project` to write it to `.mcp.json`.

## Verify

The plugin is installed when `claude plugin details aidf@synap-aidf` lists the `aidf` skill.
In a new session, invoke `/aidf:aidf` or ask something like "Parse this PDF with AIDF".

For MCP, `claude mcp get aidf` shows the connection status. Inside a session, `/mcp` shows `aidf` as connected.
Asking "Show my AIDF projects" calls the `list_projects` tool.

If it does not connect, start the server directly from a terminal:

```sh
"$(command -v aidf)" mcp </dev/null; echo $?
```

If it prints an error saying there is no API key and then `3`, no key is configured; run `aidf login` again. With a key, it exits with `0` and prints nothing.

## Update and uninstall

Update the `aidf` binary with the same request you used to install it. The install instructions only replace the file at its existing path, so your login, settings, and MCP registration stay as they are.
Restart Claude Code afterwards.

For the plugin, refresh the marketplace, update the plugin, and restart Claude Code.

```sh
claude plugin marketplace update synap-aidf
claude plugin update aidf@synap-aidf
```

Uninstall:

```sh
claude plugin uninstall aidf@synap-aidf
claude plugin marketplace remove synap-aidf
claude mcp remove aidf --scope user
```
