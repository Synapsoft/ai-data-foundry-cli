# Using aidf in Claude Desktop

Connect according to the tab you use in Claude Desktop.

| Tab | Connection | Why |
|---|---|---|
| Chat and Cowork | MCP server `aidf mcp` | The MCP server runs on this computer with your `aidf login`. Cowork's shell runs in a separate Linux VM that does not have `aidf` |
| Code tab | Plugin and MCP | Same as Claude Code. Follow the [Claude Code guide](claude-code.md) |

Install `aidf` and log in before connecting.

## Install aidf

Ask a coding agent that runs a shell (Claude Code, Codex, and so on):

```
Read https://synapfoundry.ai/static/mcp/install.md, install the aidf CLI, and register its MCP server in Claude Desktop
```

To install manually, follow the [CLI install guide](../cli.md#installation). After installing, check with `aidf version` in a terminal.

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

### Chat

Chat connects through the MCP server. Tools such as `parse_file` take file paths on the computer running Claude Desktop.
Claude Desktop does not inherit your shell's PATH and does not expand `~`, so use the absolute path of `aidf` as the `command`.
Get it with `realpath "$(command -v aidf)"` on macOS or `(Get-Command aidf).Source` in Windows PowerShell.

Open the configuration file, creating it if it does not exist:

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`

Add an `aidf` entry under `mcpServers`. Leave other server entries as they are.

```json
{
  "mcpServers": {
    "aidf": {
      "command": "/Users/me/.local/bin/aidf",
      "args": ["mcp"]
    }
  }
}
```

On Windows, double the backslashes (`"C:\\Users\\me\\AppData\\Local\\Programs\\aidf\\aidf.exe"`).
After saving, quit Claude Desktop completely and reopen it. Closing only the window does not reload the configuration.

### Cowork

Cowork uses the same MCP servers as Chat. After registering `aidf` as in [Chat](#chat), Cowork tasks can call the `aidf` tools,
and the tools read files on this computer with your `aidf login`.

Cowork runs shell commands in a separate Linux VM. Only folders you connect to the task appear there, under `$HOME/mnt`.
This computer's `aidf` binary and login are not available in that VM, so the `aidf` plugin (skill) does not work in Cowork as is.
Use the MCP server instead.

> Checked on 2026-12-03 with Claude Desktop 6.28899 for Windows and aidf 0.4.5: in Cowork, `command -v aidf` found nothing in the VM
> shell, and the `list_projects` MCP tool returned the project list.

### Code tab

The Code tab is Claude Code. Follow the [Connect section of the Claude Code guide](claude-code.md#connect) to install the plugin and register MCP.

## Verify

In a new Chat or Cowork conversation, ask "Show my AIDF projects". It works when Claude calls the `list_projects` tool and the project list appears.

If the tools do not appear, start the server from a terminal with the registered path:

```sh
/Users/me/.local/bin/aidf mcp </dev/null; echo $?
```

In PowerShell, use `$null | & "<absolute path to aidf>" mcp; $LASTEXITCODE`.
If it prints an error saying there is no API key and then `3`, no key is configured; run `aidf login` again. With a key, it exits with `0` and prints nothing.
If it works in the terminal but only Claude Desktop cannot read the key, Claude Desktop cannot reach the OS keyring.
Only in that case, add `"env": {"AIDF_API_KEY": "<key>"}` to the `aidf` entry, and do not share or commit that configuration file.

## Update and uninstall

Ask a coding agent to update the `aidf` binary with the same request you used to install it. The install instructions only replace the file at its existing path, so your login, settings, and registration stay as they are.
Restart Claude Desktop afterwards.

To remove the MCP server, delete the `aidf` entry from `claude_desktop_config.json` and restart Claude Desktop.
