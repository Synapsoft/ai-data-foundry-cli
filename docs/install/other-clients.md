# Using aidf in other MCP clients

Any client that can launch a stdio MCP server can register and use `aidf mcp`. No plugin (Skill) is provided for these clients.

## Install aidf

Ask an agent that can run shell commands:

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

Launch the server with the absolute path of `aidf` and a single argument, `mcp`. Get the absolute path with `realpath "$(command -v aidf)"` on macOS and Linux,
or `(Get-Command aidf).Source` in Windows PowerShell. GUI clients do not inherit your shell's PATH, so a bare name is not found.

Most clients read JSON of this shape:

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

On Windows, double the backslashes inside JSON.

Do not put the key in the registration. The server reads the key and settings from the same places as the CLI (`AIDF_API_KEY` > OS keyring > 0600 file).
Add `AIDF_API_KEY` to `env` only where `aidf login` is not available (for example, CI that injects the key from a secret manager).
Other environment variables are listed in the [Configuration section of the MCP guide](../mcp.md#configuration).

## Verify

It works when calling the `list_projects` tool from the client returns your project list.

If it does not connect, start the server from a terminal with the registered path:

```sh
/home/me/.local/bin/aidf mcp </dev/null; echo $?
```

If it prints an error saying there is no API key and then `3`, no key is configured; run `aidf login` again. With a key, it exits with `0` and prints nothing.

## Update and uninstall

Update the `aidf` binary with the same request you used to install it. The install instructions only replace the file at its existing path, so your login, settings, and registration stay as they are.
Restart the client afterwards.

To uninstall, delete the `aidf` entry from the client's configuration.
