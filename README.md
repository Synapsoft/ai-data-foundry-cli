<h1 align="center">aidf</h1>

<p align="center">
  <strong>Turn documents into clean Markdown and JSON, from your terminal or from any AI agent.</strong><br>
  The command-line interface and MCP server for <a href="https://synapfoundry.ai">AI Data Foundry</a>.
</p>

<p align="center">
  <a href="https://github.com/Synapsoft/ai-data-foundry-cli/releases"><img alt="Latest release" src="https://img.shields.io/github/v/release/Synapsoft/ai-data-foundry-cli"></a>
  <a href="https://github.com/Synapsoft/ai-data-foundry-cli/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Synapsoft/ai-data-foundry-cli/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://synapfoundry.ai">Website</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="docs/install/README.md">Install guides</a> ·
  <a href="docs/cli.md">CLI reference</a> ·
  <a href="docs/mcp.md">MCP reference</a> ·
  <a href="https://github.com/Synapsoft/ai-data-foundry-cli/issues">Issues</a>
</p>

<p align="center"><strong>English</strong> | <a href="README.ko.md">한국어</a></p>

<p align="center">
  <img src="docs/assets/demo.svg" alt="aidf in a terminal: log in, list projects, set a default project, parse contract.pdf to Markdown, and parse it again with --json without uploading it again" width="860">
</p>

## What is aidf?

`aidf` is a single binary that connects your machine and your AI agents to [AI Data Foundry](https://synapfoundry.ai) (AIDF),
a document processing service. Point it at PDFs and other documents and you get Markdown, JSON, XML or page images back
as local files. The same binary is a CLI for you, a plugin skill for coding agents, and an MCP server for chat clients.

- **Documents in, files out.** `aidf parse contract.pdf` uploads, runs, waits and saves the result in one step.
  A file that was already uploaded is not uploaded again.
- **Made for agents.** Every command has `--json` output and documented exit codes, the plugin teaches Claude Code and Codex
  how to use them, and `aidf mcp` serves 33 tools to MCP clients such as Claude Desktop and Cursor.
- **Your workflow, as YAML.** Read and edit the project's workflow as a spec file, test-run it on one file without touching
  production documents, and inspect what each stage produced.
- **The key stays with you.** You enter the API key once at the `aidf login` prompt. Agents run `aidf` or `aidf mcp`,
  which read the saved key, so the key never goes into a conversation or an MCP config.

## Quick start

You need an [AIDF](https://synapfoundry.ai) account and an API key. The key's user needs permissions in the target project:
**All data access** to upload and run documents, and **Edit and run flows** to change workflows.

**1. Install the plugin** in Claude Code or Codex:

```sh
# Claude Code
claude plugin marketplace add https://github.com/Synapsoft/ai-data-foundry-cli.git
claude plugin install aidf@synap-aidf

# Codex CLI
codex plugin marketplace add https://github.com/Synapsoft/ai-data-foundry-cli.git --ref releases
codex plugin add aidf@synap-aidf
```

**2. Install the CLI with the plugin.** In a new session, ask the agent:

```
Install the aidf CLI and get it ready to use
```

The agent downloads the binary for your OS, verifies its checksum and puts it on your PATH.
Then log in **in your own terminal**, so the agent never sees the key:

```sh
aidf login                      # paste the API key at the prompt (input is hidden)
aidf config set project <id>    # needed with several projects, or for a project you joined as a member
```

**3. Check the connection.** Ask the agent:

```
Show my AIDF projects
```

When the list appears, you are ready: "Parse ~/Documents/contract.pdf with AIDF".
If it does not, see [Troubleshooting](#troubleshooting).

Using Claude Desktop or Cursor? Register the MCP server instead: see [Supported agents](#supported-agents).

## Supported agents

| Agent | Recommended connection | Guide |
|---|---|---|
| Claude Code | Plugin (skill), optionally MCP too | [claude-code.md](docs/install/claude-code.md) |
| Codex CLI | Plugin (skill), optionally MCP too | [codex.md](docs/install/codex.md) |
| Claude Desktop · Code tab | Same as Claude Code | [claude-code.md](docs/install/claude-code.md) |
| Claude Desktop · Chat and Cowork | MCP server | [claude-desktop.md](docs/install/claude-desktop.md) |
| Cursor | MCP server | [cursor.md](docs/install/cursor.md) |
| Other stdio MCP clients | MCP server | [other-clients.md](docs/install/other-clients.md) |

Agents that run a shell use the plugin: the skill tells them how to call `aidf`, and they read the `--json` output and exit codes.
Other clients call the same features as MCP tools. In Claude Desktop, Cowork runs shell commands in a separate Linux VM
that does not have your `aidf` or login, so use the MCP server there as in Chat.
[Choosing what to connect](docs/install/README.md#choosing-what-to-connect) explains the difference.

### Without the plugin

The same skill is embedded in the binary. Install the CLI ([Install](#install)) and run `aidf skill install` to copy it into
`~/.claude/skills/aidf` (Claude Code) and `~/.agents/skills/aidf` (Codex). Use either the plugin or `aidf skill install`,
not both, or the skill shows up twice.

## Features

**Parse documents**

```sh
aidf parse contract.pdf --output md          # one file → contract.md
aidf parse ./inbox --dest out --output json  # a whole folder, 4 files at a time
aidf submit big.pdf && aidf wait <uuid>      # start now, collect later
```

`--output` takes `md`, `json`, `xml`, `images`, `zip` or `all`. Results are saved as local files, and the exit code tells
succeeded, failed and awaiting review apart, so scripts and agents can branch on it.

**Edit and test workflows**

```sh
aidf flow describe > flow.yaml               # the active workflow as a spec
aidf flow apply flow.yaml --dry-run          # validate the change, save nothing
aidf flow test --active sample.pdf           # test-run one file; production documents are untouched
aidf flow trace <flowId> <traceId> --nodes   # what each stage produced
```

**33 MCP tools**

`aidf mcp` is a stdio server. It reads the key and settings saved by `aidf login`.

<details>
<summary>Tool list</summary>

| Purpose | Tools |
|---|---|
| Parse documents | `list_projects`, `parse_file`, `check_result` |
| Manage documents and folders | `list_documents`, `move_document`, `set_document_category`, `list_folders`, `create_folder`, `create_folder_path`, `move_folder`, `delete_folder`, `download_zip` |
| Categories | `list_categories`, `create_category` |
| Control runs | `run_documents`, `stop_all`, `resume_all`, `list_runs` |
| Read and edit workflows | `list_flows`, `get_active_flow`, `set_active_flow`, `describe_flow`, `list_stages`, `apply_flow_spec`, `create_flow_from_spec` |
| Test runs and run history | `test_run`, `test_run_status`, `stop_test_run`, `list_traces`, `get_trace`, `get_trace_nodes`, `list_node_outputs`, `download_node_output` |

Arguments and the workflow spec format are in the [MCP reference](docs/mcp.md).

</details>

Folders, categories, review assignment, webhooks and more are covered in the [CLI reference](docs/cli.md).
A few commands, such as review assignment and webhook history, need a project admin.

## How it works

```mermaid
flowchart LR
    you["You<br>(terminal)"] -->|aidf parse| bin
    agent["Claude Code · Codex<br>(plugin skill)"] -->|runs aidf| bin
    chat["Claude Desktop · Cursor<br>(MCP client)"] -->|stdio| mcp["aidf mcp"]
    mcp --- bin["aidf binary<br>key from aidf login"]
    bin -->|HTTPS, API key| aidf[("AI Data Foundry")]
    aidf -->|Markdown · JSON · XML · images| files["Local files"]
```

1. `aidf` uploads the files to your AIDF project and starts the project's active workflow.
2. AIDF processes them in the cloud. `aidf` waits and downloads the results.
3. The results land as files next to you, and `aidf` remembers what it uploaded so the next run does not upload the same file again.

The CLI and the MCP server are the same binary and share one configuration, so you can use both at once.

## Install

The quick start installs the CLI through an agent. Other ways:

| How | Command |
|---|---|
| Ask any coding agent | `Read https://synapfoundry.ai/static/mcp/install.md and install the aidf CLI` |
| Go 1.26+ | `go install github.com/Synapsoft/ai-data-foundry-cli/cmd/aidf@latest` |
| Download | [GitHub Releases](https://github.com/Synapsoft/ai-data-foundry-cli/releases) · [manual steps](docs/cli.md#installation) |

Single binary for macOS, Linux and Windows (amd64 and arm64).
Add a client name to the agent request to also register the MCP server, for example "install it and register the MCP server in Claude Desktop".
The same request migrates an existing `adf-mcp` installation.

`aidf update` replaces the binary with the latest release. If you use the plugin, update it too; an older skill may use flags
the current CLI does not have. Each [client guide](docs/install/README.md) shows how.

## Configuration

The CLI and the MCP server share the same configuration. Environment variables take precedence over saved values.

| What | Saved with | Environment variable |
|---|---|---|
| API key | `aidf login` (OS keyring; without one, a file with 0600 permissions) | `AIDF_API_KEY` |
| Server address | `aidf config set base_url <url>` | `AIDF_BASE_URL` |
| Default project | `aidf config set project <id>` | `AIDF_DEFAULT_PROJECT_ID` |

`aidf projects` lists the projects the key's user owns. If you own exactly one, it is used by default.
Other settings are in [docs/mcp.md](docs/mcp.md#configuration) and [docs/cli.md](docs/cli.md#configuration-precedence).

## Good to know

- **The key acts as its user.** An agent connected through the CLI or MCP can do whatever that user can in the project,
  such as uploading and deleting documents, changing workflows and starting runs. Run `aidf logout` after use on shared machines.
- **Runs use credits.** Running or test-running documents consumes credits, just like running them from the web console.
- **Safe defaults.** `apply_flow_spec` previews changes unless you turn off `dry_run`. `resume_all` runs unprocessed documents
  and turns the project's automatic runs on; to run only selected documents, use `run_documents`. `stop_all` turns automatic runs off.
- **Update check.** The MCP server checks `https://synapfoundry.ai/static/mcp/latest.json` once at startup and reports a newer
  version in the `update_notice` field of tool responses. CLI commands check once a day and print a notice to stderr.
  Set `AIDF_UPDATE_CHECK=false` to turn this off.
- **No telemetry.** No usage statistics are collected. Requests to AIDF and to the distribution mirror (update check and binary
  download) send `aidf/<version> (<OS>/<arch>; cli|mcp)` as the User-Agent.

## Troubleshooting

| Symptom | Fix |
|---|---|
| "No API key" error (exit code 3) | Run `aidf login`. If only a GUI client cannot read the key, add `AIDF_API_KEY` to the `env` of its MCP registration |
| AIDF authentication failed (401) | Check that the key was issued by the server in the current `base_url` (`aidf config list`). If you switched servers, run `aidf login` again |
| The MCP server does not connect | Check that the MCP configuration's `command` is the absolute path of `aidf` and `args` is `mcp`. GUI clients do not inherit your shell's PATH |
| "No active flow" when running | Check with `aidf flow active`; if there is none, create one with `aidf flow use parse` |
| macOS "unidentified developer" | `xattr -d com.apple.quarantine <path to aidf>` |

Each [client guide](docs/install/README.md) has a "Verify" section, and installation issues are covered in Appendix B of the
[install instructions](packaging/install.md).

## Documentation

- [docs/install/](docs/install/README.md): installing, connecting and updating per client
- [docs/cli.md](docs/cli.md): `aidf` commands, flags, exit codes and output formats
- [docs/mcp.md](docs/mcp.md): `aidf mcp` tools, the workflow spec and usage notes
- [docs/plugins.md](docs/plugins.md): plugin packaging and verification (for maintainers)
- [packaging/install.md](packaging/install.md): install instructions that agents follow (published as-is on the distribution mirror)
- [CONCEPTS.md](CONCEPTS.md): domain vocabulary

## Community and support

- **Bugs and feature requests:** [GitHub Issues](https://github.com/Synapsoft/ai-data-foundry-cli/issues)
- **Product feedback:** [feedback form](https://form.synapoffice.com/r/efa_61)
- **Security:** report vulnerabilities privately as described in [SECURITY.md](SECURITY.md), not in a public issue
- **Contributing:** see [CONTRIBUTING.md](CONTRIBUTING.md)

## Development

Building requires Go 1.26 or later. Plugin checks run with Python 3.

```sh
go build ./...
CGO_ENABLED=0 go build -o aidf ./cmd/aidf
```

Run the same checks as CI locally:

```sh
test -z "$(gofmt -l .)" && go vet ./... && go test -race ./...    # also checks the commands and links in the docs
bash scripts/check-public-tree.sh                                  # English only, no internal references
python3 packaging/build-plugins.py --check                         # plugin source matches the host manifests
python3 -m unittest discover -s packaging -p 'test_plugins.py'
python3 -m unittest discover -s evals/aidf -p 'test_*.py'          # skill evaluation harness
bash packaging/publish_test.sh                                     # distribution mirror publish script
```

[MCP Inspector](https://modelcontextprotocol.io/docs/tools/inspector) sends requests straight to the MCP server:

```sh
npx @modelcontextprotocol/inspector "$(command -v aidf)" mcp
```

Piping JSON-RPC requests from a file (`aidf mcp < req.jsonl`) closes stdin before the responses arrive and ends with
`server is closing: EOF`. Keep stdin open like a real client does and read the response to each request.

| Path | Role |
|---|---|
| `cmd/aidf` | Binary entry point |
| `internal/ops` | Upload, run, wait and result retrieval shared by the CLI and MCP |
| `internal/cli`, `internal/tools` | CLI command table (including `aidf mcp`) and MCP tool definitions |
| `internal/api` | AIDF REST client (public endpoints only) |
| `plugins/aidf` | Agent Skill and plugin manifests |
| `evals/aidf` | Skill evaluation harness and cases |
| `packaging` | Install instructions, mirror publishing and plugin build scripts |

To release, push a `vX.Y.Z` tag. GitHub Actions builds `aidf` with GoReleaser (six `aidf_*` archives) and
`packaging/publish.sh` uploads them to the distribution mirror (`https://synapfoundry.ai/static/mcp/`).

The detailed documentation under `docs/` is maintained in English only. Translations of this README live in
`README.<lang>.md`; add a link to the language line at the top of every README when you add one.

## License

[Apache License 2.0](LICENSE). Copyright 2026 Synapsoft Corp.
