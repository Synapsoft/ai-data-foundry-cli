# aidf install instructions (for LLM agents to execute)

If `aidf` is already installed, update it with `aidf update`. Skills installed with `aidf skill install` are updated along with it.

> Run these instructions in an agent with web and shell access, such as Claude Code, Cursor Agent, or Codex CLI, or install directly with the commands below.
>
> If you want to use aidf from a client that cannot run a shell (for example, Claude Desktop without tools), run these instructions in a coding agent
> to install it, then register it with that client in step 5.
>
> **Language**: Reply in the language the user used to ask for the installation (a Korean request gets Korean, an English request gets English, and so on).
> Write explanations, questions, and guidance shown to the user in that language, but do not translate shell commands, file paths, environment variable names, configuration keys,
> or strings that programs print (for example, `aidf: ...` error lines); keep them as they are.
>
> **To the agent**: Perform the steps in order, starting from step 0. Run only the commands for the user's OS in each step.
> Perform step 5 (MCP registration) only if the user wants to use an MCP client. Skip it if they asked only for the CLI.
> A new installation performs no destructive operations (deleting or overwriting existing files); **the only exception is replacing the existing binary during an update **.
> Delete an old `adf-mcp` binary in step 7 only **after asking the user first** and only if they agree.
> If a step fails, explain the cause to the user and stop. If something unexpected happens during installation (download or verification failure, execution errors, and so on),
> open the feedback form `https://form.synapoffice.com/r/efa_61` in a browser (open it for the user if you can, otherwise give them the URL),
> or point them to `https://github.com/Synapsoft/ai-data-foundry-cli/issues`, so the user can report the problem.

`aidf` is a command-line tool for document parsing, conversion, and workflows in AI Data Foundry (AIDF).
In terminals and scripts it is a command-line tool, and run as `aidf mcp` it becomes the stdio MCP server used by MCP clients (Claude Code, Claude Desktop, Codex, and so on).
Once the API key is saved with `aidf login`, the CLI and the MCP server both use it.

- Distribution base URL: `https://synapfoundry.ai/static/mcp/`

---

## Step 0. Check for an existing installation

macOS/Linux:

```bash
command -v aidf; command -v adf-mcp
ls ~/.local/bin/adf-mcp /usr/local/bin/adf-mcp 2>/dev/null
```

Windows PowerShell:

```powershell
Get-Command aidf -ErrorAction SilentlyContinue
Test-Path "$env:LOCALAPPDATA\Programs\adf-mcp\adf-mcp.exe"
```

- **If `aidf` exists (update)**: run `aidf update`. Skills installed with `aidf skill install` are moved to the same version.
  Leave settings, the keyring, and MCP registrations alone and skip steps 1–5. If no skill is installed and the user uses Claude Code or Codex, perform only the skill installation from step 4.
  Restart the MCP client and verify with step 6.
  If `aidf update` fails, tell the user why, then use steps 1–3 to replace the binary **at the executable path found in step 0**.
- **If `aidf` does not exist (new install)**: perform steps 1–4. If the user wants to use it from an MCP client, **ask** which client to register it with
  (Claude Code / Claude Desktop / Cursor / Codex CLI / other — skip the question if the conversation already makes it clear), and also perform steps 5 and 6.
- **If an old `adf-mcp` exists**: after finishing steps 1–3 of the applicable branch above, you must perform **step 7 (migrating from the old MCP server)**.
  Step 7 replaces login (step 4) and registration (step 5) by following the existing configuration. The old binary is no longer distributed; the MCP server is now `aidf mcp`.
  Even if you cannot find the binary, treat it the same way when an MCP registration has an entry pointing to `adf-mcp` (usually named `adf`).

**When you arrived through an update request** (for example, "Read https://synapfoundry.ai/static/mcp/install.md and update"): when a newer version is available, the old `adf-mcp` tells the user to run
`"https://synapfoundry.ai/static/mcp/install.md 읽고 업데이트 진행해줘"` (Korean for "read install.md and update").
If you arrived with this sentence and `aidf` does not exist, this is an update for an `adf-mcp` user. Install `aidf` fresh (steps 1–3) and migrate with step 7.
Do not ask which client to register with; use the places where existing registrations are.

## Step 1. Detect the OS and architecture

On macOS/Linux, check with `uname -s` and `uname -m`.
In Windows PowerShell, check `$env:PROCESSOR_ARCHITECTURE` and `$env:PROCESSOR_ARCHITEW6432`.
In an x64-emulated shell on ARM64 Windows, `PROCESSOR_ARCHITECTURE` shows `AMD64`,
so `PROCESSOR_ARCHITEW6432=ARM64` takes precedence.

| OS | Architecture | Asset name (`<ver>` is the version found in step 2) |
|---|---|---|
| macOS | Intel x86_64 | `aidf_<ver>_darwin_amd64.tar.gz` |
| macOS | Apple Silicon arm64 | `aidf_<ver>_darwin_arm64.tar.gz` |
| Linux | x86_64 | `aidf_<ver>_linux_amd64.tar.gz` |
| Linux | aarch64/arm64 | `aidf_<ver>_linux_arm64.tar.gz` |
| Windows | AMD64 | `aidf_<ver>_windows_amd64.zip` |
| Windows | ARM64 | `aidf_<ver>_windows_arm64.zip` |

## Step 2. Download and verify

Read `version`, `baseUrl`, and `assets` from `https://synapfoundry.ai/static/mcp/latest.json` and
confirm that the asset from the table above **actually exists**. If it does not (an old release), stop the installation and tell the user.
`baseUrl` must start with `https://synapfoundry.ai/static/mcp/`. If it does not (especially if it is `http://` or another host), stop.
The URLs are `<baseUrl><asset>` and `<baseUrl>checksums.txt`.
Example: `https://synapfoundry.ai/static/mcp/v<ver>/aidf_<ver>_linux_amd64.tar.gz`.
Do not guess versions or URLs that are not in the manifest.

macOS/Linux (replace `<baseUrl>` and `<asset>` with the values you found and run in the same shell and directory. **Remember this directory path — step 3 continues here**):

```bash
cd "$(mktemp -d)" && pwd
curl -fLO '<baseUrl><asset>'
curl -fLO '<baseUrl>checksums.txt'
# Extract exactly one matching line. Fail if it is missing or duplicated.
awk -v name='<asset>' '$2 == name {print; n++} END {if (n != 1) exit 1}' checksums.txt > selected-checksum.txt
# Stop if the previous command failed.
if command -v sha256sum >/dev/null; then sha256sum -c selected-checksum.txt
else shasum -a 256 -c selected-checksum.txt; fi
```

Windows PowerShell (`<asset>` is the name chosen from the table):

```powershell
$d = Join-Path $env:TEMP ([guid]::NewGuid().ToString())
New-Item -ItemType Directory -Path $d -ErrorAction Stop | Out-Null
Set-Location $d
$asset = '<asset>'
Invoke-WebRequest '<baseUrl><asset>' -OutFile $asset -ErrorAction Stop
Invoke-WebRequest '<baseUrl>checksums.txt' -OutFile checksums.txt -ErrorAction Stop
$rows = @(Get-Content checksums.txt | Where-Object { ($_ -split '\s+')[1] -ceq $asset })
if ($rows.Count -ne 1) { throw 'checksum entry missing or duplicated' }
$expected = ($rows[0] -split '\s+')[0]
if ((Get-FileHash $asset -Algorithm SHA256).Hash.ToLower() -ne $expected) { throw 'checksum mismatch' }
```

**If any download or verification command fails, stop immediately and do not extract or install anything.**

## Step 3. Install and PATH

Continue in the verified temporary directory (if your environment resets the cwd between shell calls, `cd` to the remembered path first). The archive contains the `aidf` binary with `LICENSE` and `THIRD_PARTY_NOTICES`.

### macOS / Linux

New install:

```bash
tar -xzf '<asset>'
mkdir -p "$HOME/.local/bin"
mv aidf "$HOME/.local/bin/aidf"
export PATH="$HOME/.local/bin:$PATH"
aidf version
```

To make the PATH permanent, add `export PATH="$HOME/.local/bin:$PATH"` to your shell's configuration file
(`~/.bashrc`, `~/.zshrc`, and so on) without duplicating it.

For a manual update, after `tar -xzf '<asset>'`, replace the existing path found in step 0 **with `mv`, not `cp`**: `mv aidf <existing path>`.
Check with `aidf version`. Do not delete settings, the keyring, or the state DB.

If macOS warns about an unsigned binary, run
`xattr -d com.apple.quarantine "$HOME/.local/bin/aidf"` only on the file whose checksum you verified (substitute the path if it is installed elsewhere).

### Windows

New install:

```powershell
$bin = Join-Path $env:LOCALAPPDATA 'Programs\aidf'
Expand-Archive $asset -DestinationPath $bin -Force -ErrorAction Stop
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $bin) {
    $newPath = (@($userPath, $bin) | Where-Object { $_ }) -join ';'
    [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
}
$env:Path = "$bin;$env:Path"
aidf version
```

The user PATH also applies to new terminals.

For a manual update, do not quit the client; replace the file by renaming it:
`Rename-Item "<existing path>\aidf.exe" "aidf.exe.old"` → place the new `aidf.exe` at the original path → check `aidf version` →
tell the user to restart the client, and to delete the `.old` file after restarting.

## Step 4. Log in

Do not take the API key through the conversation or command arguments. Have the user type it at the `aidf login` prompt **in their own terminal** (the input is not shown on screen).
The key is an **API key issued in the AIDF console**. It acts with its user's permissions: the user needs **All data access** in the target project to upload and run documents, and **Edit and run flows** to change workflows.

```sh
aidf login
aidf projects
# Lists only projects the user owns. With several, pick a publicId; for a project joined as a member, ask the user for its publicId.
aidf config set project <publicId>
aidf flow active
# Run only once, in a new project with no active flow.
aidf flow use parse
```

`login` saves to the OS keyring (macOS Keychain, Windows Credential Manager, Linux Secret Service),
and on systems without a keyring (such as headless Linux) to a file with 0600 permissions (`<config directory>/aidf/credentials`).
The `AIDF_API_KEY` environment variable, if set, takes precedence over the saved key. `aidf logout` deletes the key from both stores, but the user must unset the environment variable themselves.
Do not log out an existing user just to verify.

`flow use parse` creates a flow only when there is no active flow; if one exists, it creates nothing and prints its id. `--activate` replaces the existing active flow with the new one, so use it only when the user asks.

### Install the skill (Claude Code, Codex)

If the user works in Claude Code or Codex CLI, install the aidf skill. The skill teaches the agent how to use the `aidf` commands.
Skip this step when the agent already has the aidf skill from the `aidf` plugin (marketplace): with both, the same skill shows up twice.

```sh
aidf skill install
```

It finds the installed agents and creates an `aidf` folder in the user's skills folder (Claude Code: `~/.claude/skills/aidf`, Codex: `~/.agents/skills/aidf`).
To install for only one of them, add `--claude` or `--codex`. If neither is found, ask the user which agent they use and run it again with that flag.
If a folder with the same name already exists and was not created by aidf, the installation stops. Replace that folder with `--force` only after asking the user and getting their agreement.
The skill becomes visible only after the agent is restarted or a new session is opened.

To check with the CLI right away, run `aidf parse sample.pdf --dest out` on a small sample the user chooses (this consumes credits).
Confirm that it exits successfully and that result files exist under `out/` with content, then report the paths.
If it is waiting for review or timed out, report the returned UUID and status, and continue with `aidf wait` and `aidf result` on that UUID.

## Step 5. Register with the MCP client (only the relevant section)

The MCP server is `aidf mcp`. The key is read from the `aidf login` store from step 4, so **do not put the API key in the MCP configuration.**
The default project also comes from the value saved with `aidf config set`.

Below, `<AIDF>` = the **absolute path** of the installed `aidf`. GUI clients such as Claude Desktop do not inherit the shell's PATH
and do not expand `~`, so always use the absolute path. On macOS/Linux, use the output of:

```bash
realpath "$(command -v aidf)"
```

On Windows, use the output of `(Get-Command aidf).Source` (for example, `C:\Users\<user>\AppData\Local\Programs\aidf\aidf.exe`).

### Claude Code

```bash
claude mcp add aidf --scope user -- <AIDF> mcp
```

(To use it only in the current project, omit `--scope user`. Alternatively, add the "Other" JSON below to `.mcp.json` directly.)

### Claude Desktop

Merge `mcpServers.aidf` from the "Other" JSON below into the configuration file:

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`

Restart Claude Desktop completely after editing.

### Cursor

Merge the "Other" JSON below into `~/.cursor/mcp.json` (for a single project, `<project>/.cursor/mcp.json`).

### Codex CLI

Add to `~/.codex/config.toml`:

```toml
[mcp_servers.aidf]
command = "<AIDF>"
args = ["mcp"]
```

### Other MCP clients (common stdio JSON)

```json
{
  "mcpServers": {
    "aidf": {
      "command": "<AIDF>",
      "args": ["mcp"]
    }
  }
}
```

On Windows, double the backslashes inside JSON (`"C:\\Users\\<user>\\AppData\\Local\\Programs\\aidf\\aidf.exe"`).

Put `"AIDF_API_KEY"` in `env` only where `aidf login` is not available (for example, CI that injects the key from a secret manager).
The environment variable takes precedence over the saved key. Because the API key acts with its user's project permissions, do not commit that configuration file to a repository,
and on macOS/Linux apply `chmod 600 <config file>`.

## Step 6. Verify

1. If `aidf projects` prints the project list, the key and the server connection are working.
2. If you registered MCP, restart the client (in Claude Code, check the connection with `/mcp`), then call the **`list_projects`** tool of the `aidf` server; the installation is complete when the project list appears.
3. If the MCP server does not connect, run `<AIDF> mcp </dev/null` in a shell (PowerShell: `$null | & "<AIDF>" mcp`). Without a key it prints an `aidf: ...` error saying there is no API key and exits with code 3. In that case, guide the user through `aidf login` from step 4 again.
4. **To the agent**: when done, report a summary to the user: install path, where the login is stored, where the skill was installed, where it was registered, and the verification results.

## Step 7. Migrating from the old MCP server

Perform this only if step 0 found the old `adf-mcp` (usually registered as `adf`, environment variables `ADF_*`).
Install `aidf` first with steps 1–3. `aidf` does not read `ADF_*` environment variables, so leaving the registration as it is loses the key.

1. **Find existing registrations.** Find every MCP server entry below whose command points to `adf-mcp`. Note each entry's name, scope, and the variable names in its `env`.
   - Claude Code: `claude mcp list`, then `claude mcp get <name>` to check the command and scope
   - Claude Desktop: `claude_desktop_config.json` (path in step 5)
   - Cursor: `~/.cursor/mcp.json`, `<project>/.cursor/mcp.json`
   - Codex CLI: `~/.codex/config.toml`
   - The project's `.mcp.json`

   Even if an API key value appears in the output or a file, do not copy it into the conversation, command arguments, or other files.
2. **Move the key.** As in step 4, have the user run `aidf login` **in their own terminal** and type the key themselves.
   The key is `ADF_API_KEY` in the old registration's `env`. Tell the user to copy it from that configuration file themselves or issue a new one in the AIDF console.
   Do not read the key and pass it to `aidf login` yourself.
   If there was an `ADF_BASE_URL`, move it with `aidf config set base_url <value>` **before** logging in,
   and if there was an `ADF_DEFAULT_PROJECT_ID`, move it with `aidf config set project <value>`.
   Confirm that `aidf projects` succeeds.
3. **Register again.** For each entry found, delete the old entry and register **in the same scope and the same configuration file** with the name `aidf`, command `<AIDF>`, and a single argument, `mcp`.
   Do not put the key, server address, or default project (`ADF_API_KEY`, `ADF_BASE_URL`, `ADF_DEFAULT_PROJECT_ID`) in `env`.
   If the user wants to keep other `env` values (`ADF_OUTPUT_DIR`, `ADF_POLL_TIMEOUT`, `ADF_UPDATE_CHECK`, and so on), rename them to `AIDF_*` (for example, `ADF_OUTPUT_DIR` → `AIDF_OUTPUT_DIR`). Names left as `ADF_*` are ignored.
   In Claude Code, do this (`-e` only when there is a value to move):

   ```bash
   claude mcp remove <old name> --scope <existing scope>
   claude mcp add aidf --scope <existing scope> [-e AIDF_OUTPUT_DIR=<value>] -- <AIDF> mcp
   ```

   In JSON and TOML files, delete the `mcpServers.adf` (or `[mcp_servers.adf]`) entry and add the `aidf` entry from step 5. Do not touch other server entries in the file.
4. **Verify.** Restart the client and check `list_projects` with step 6. If the user works in Claude Code or Codex, also install the skill as in step 4.
5. **Clean up the old binary.** **Ask** the user whether to delete the old binary and delete it only if they agree (macOS/Linux: the `adf-mcp` file found in step 0;
   Windows: the `%LOCALAPPDATA%\Programs\adf-mcp` folder. If it cannot be deleted because it is running, delete it after restarting the client).
   Also tell the user that registrations pointing to the old binary may remain elsewhere, such as other projects' `.mcp.json`.
6. **Old results folder.** `aidf` does not use `adf-mcp`'s results folder (`adf-mcp` in the OS temporary directory), so it is no longer cleaned up by the TTL.
   Tell the user they may delete it if they do not need it (ask first if you want to delete it yourself).

---

## Update notices

CLI commands (`aidf parse` and so on) print a notice to stderr when a newer version exists. They check once a day.
`aidf mcp` checks for a newer version at startup and, if there is one, reports it in the `update_notice` field of a tool response (once per session).
When you get a notice, pass it on to the user, and if they agree, update with `aidf update`.
To turn notices off, set `AIDF_UPDATE_CHECK=false` (for MCP, put it in the `env` of the registration).
Settings and credentials are kept, so there is no need to log in again after updating.

## Appendix A. Configuration

The key and default project are saved with `aidf login` and `aidf config set`, and can be overridden with the environment variables below (environment variables take precedence).

| Variable | Default | Description |
|------|--------|------|
| `AIDF_API_KEY` | Key saved by `aidf login` | Bearer API key (acts with its user's project permissions) |
| `AIDF_DEFAULT_PROJECT_ID` | Value of `aidf config set project` | Default project publicId |
| `AIDF_OUTPUT_DIR` | OS temp/aidf-mcp | Where MCP results are saved |
| `AIDF_RESULT_TTL` | `86400` | Result retention TTL (seconds; deleted automatically after 24 hours) |
| `AIDF_POLL_TIMEOUT` | `180` | Maximum seconds of synchronous polling |
| `AIDF_MAX_RESULT_BYTES` | `1073741824` | Cumulative limit for result downloads and extraction (1 GiB) |
| `AIDF_UPDATE_CHECK` | `true` | New-version notices from the CLI and `aidf mcp`. `false` turns them off |

## Appendix B. Troubleshooting

| Symptom | Fix |
|------|------|
| macOS "unidentified developer" | `xattr -d com.apple.quarantine <AIDF>` |
| `command not found` / MCP server fails to start | Check that the registration's command is the absolute path `<AIDF>` and the argument is `mcp` |
| "No API key" error (exit code 3) | Have the user run `aidf login`. If a GUI client cannot read the keyring, put `AIDF_API_KEY` in the `env` of the MCP registration |
| sha256 mismatch | Retry the download. If it keeps happening, report it as described below |
| `latest.json` or asset download fails | Check your corporate network or proxy settings (`https_proxy`) and retry |
| `list_projects` error | Check whether `aidf projects` shows the same error. Check that the key is valid and that its user has permissions in the target project (`aidf project access`) |
| "No active flow" error when running | Run `aidf flow use parse` or configure an active flow in the AIDF console |

Report any problem the table above does not solve through the feedback form, https://form.synapoffice.com/r/efa_61 (open it in a browser and submit), or on GitHub Issues: https://github.com/Synapsoft/ai-data-foundry-cli/issues
