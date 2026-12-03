# Using aidf in Cursor

Register `aidf mcp` in Cursor and its agent can call the MCP tools. The Cursor agent can also run `aidf` commands directly in its terminal.

## Install aidf

Ask the Cursor agent:

```
Read https://synapfoundry.ai/static/mcp/install.md, install the aidf CLI, and register its MCP server in Cursor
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

Use the absolute path of `aidf` as the `command`. Get it with `realpath "$(command -v aidf)"` on macOS and Linux, or `(Get-Command aidf).Source` in Windows PowerShell.

Add an `aidf` entry to the configuration file. Create the file if it does not exist, and leave other server entries as they are.

- All projects: `~/.cursor/mcp.json` (on Windows, `%USERPROFILE%\.cursor\mcp.json`)
- One project: `<project>/.cursor/mcp.json`

```json
{
  "mcpServers": {
    "aidf": {
      "command": "/home/me/.local/bin/aidf",
      "args": ["mcp"]
    }
  }
}
```

On Windows, double the backslashes (`"C:\\Users\\me\\AppData\\Local\\Programs\\aidf\\aidf.exe"`).
The key is read from the `aidf login` store, so the registration contains no key.

## Verify

Check that `aidf` is enabled in the MCP list of Cursor's settings. Asking the agent "Show my AIDF projects" calls the `list_projects` tool.

If it does not connect, start the server from a terminal with the registered path:

```sh
/home/me/.local/bin/aidf mcp </dev/null; echo $?
```

In PowerShell, use `$null | & "<absolute path to aidf>" mcp; $LASTEXITCODE`.
If it prints an error saying there is no API key and then `3`, no key is configured; run `aidf login` again. With a key, it exits with `0` and prints nothing.

## Update and uninstall

Update the `aidf` binary with the same request you used to install it. The install instructions only replace the file at its existing path, so your login, settings, and registration stay as they are.
Restart Cursor afterwards.

To uninstall, delete the `aidf` entry from `mcp.json`.
