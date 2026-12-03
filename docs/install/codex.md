# Using aidf in Codex CLI

In Codex CLI, the plugin runs `aidf` through the shell. Registering the MCP server gives you the same features as tool calls. You can use both at once. [Choosing what to connect](README.md#choosing-what-to-connect)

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
aidf skill install --codex
```

`aidf update` also updates this skill. Open a new session after installing.

### Plugin

The plugin contains only the skill. It ships no key and no binary, so finish installing aidf and logging in first.
Add the marketplace from the Git URL or from a local checkout.

```sh
codex plugin marketplace add https://github.com/Synapsoft/ai-data-foundry-cli.git --ref releases
codex plugin add aidf@synap-aidf
```

With a local checkout, pass its path instead of the URL (`codex plugin marketplace add /path/to/ai-data-foundry-cli`).

### MCP server

The key is read from the `aidf login` store, so the registration contains no key. Register the absolute path of `aidf`.

macOS and Linux:

```sh
codex mcp add aidf -- "$(realpath "$(command -v aidf)")" mcp
```

Windows PowerShell:

```powershell
codex mcp add aidf -- (Get-Command aidf).Source mcp
```

Instead of the command, you can also write it directly in `~/.codex/config.toml` (on Windows, `%USERPROFILE%\.codex\config.toml`).

```toml
[mcp_servers.aidf]
command = "/home/me/.local/bin/aidf"
args = ["mcp"]
```

## Verify

The plugin is installed when `codex plugin list --marketplace synap-aidf` shows `aidf` as installed.
In a new session, pick `aidf:aidf` in the skill picker or ask with `$aidf:aidf`. The skill is also selected automatically for ordinary AIDF requests.

For MCP, the server is registered when `codex mcp get aidf` shows the command and the `mcp` argument.
Asking "Show my AIDF projects" in a session calls the `list_projects` tool.

If it does not connect, start the server directly from a terminal:

```sh
"$(command -v aidf)" mcp </dev/null; echo $?
```

If it prints an error saying there is no API key and then `3`, no key is configured; run `aidf login` again. With a key, it exits with `0` and prints nothing.

## Update and uninstall

Update the CLI and the skills installed with `aidf skill install` together:

```sh
aidf update
```

If you installed the plugin from the marketplace, run `aidf update --with-plugin` to update the plugin as well.

If your CLI does not have the `update` command yet, get the new binary with the [Install aidf](#install-aidf) steps above and then run it. If you registered the official Git marketplace without a branch, or from the previous Git address, this command moves it to the release-only `releases` branch of the current repository. If you registered a local checkout or another Git URL, update the plugin directly from that source.

To only check, run `aidf update --check`. Update notices from regular CLI commands go to stderr and can be turned off with `--quiet` or `AIDF_UPDATE_CHECK=false`. Restart Codex after updating the plugin.

Uninstall:

```sh
codex plugin remove aidf@synap-aidf
codex plugin marketplace remove synap-aidf
codex mcp remove aidf
```

## Publishing a release

Before creating the release tag `vX.Y.Z`, set the version in `plugins/aidf/plugin.json` and the skill's `Minimum CLI release` to `X.Y.Z`, then refresh the per-host manifests with `python3 packaging/build-plugins.py --sync`.

The tag workflow publishes the CLI to the public mirror, checks the mirrored assets, and then advances the `releases` branch to the same tag. The Claude Code marketplace also installs the plugin from this branch. If the mirror already has a newer version, an older tag is not published. The release workflow pushes to `releases` with the workflow's `GITHUB_TOKEN`, so branch protection rules on `releases` must allow GitHub Actions to push.
