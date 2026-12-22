# aidf — agent development guide

This repository contains the Go CLI `aidf`, its stdio MCP server `aidf mcp`, and the Claude Code / Codex plugin (`plugins/aidf`).
The CLI and MCP server call only AIDF's public REST API, authenticating with an API key as a Bearer token.

aidf is a global service: write code comments, CLI/MCP messages, docs and commit messages in English.
The only localized file is `README.<lang>.md` (currently `README.ko.md`).

## Commands

Requires Go 1.26.

- Build: `go build ./...`
- Test: `go test ./...` (CI also runs `go vet ./...`, `gofmt -l .` and `go test -race ./...`)
- Release binary: `CGO_ENABLED=0 go build -o aidf ./cmd/aidf`
- Plugin checks: `python3 packaging/build-plugins.py --check` and `python3 -m unittest discover -s packaging -p 'test_plugins.py'`

## Layout

| Path | Role |
|------|------|
| `cmd/aidf/` | Entry point for the CLI and `aidf mcp` (see `docs/cli.md`, `docs/mcp.md`) |
| `internal/config/` | Settings. Environment variables use the `AIDF_*` prefix; the CLI config file is `<UserConfigDir>/aidf/config.json` |
| `internal/credentials/` | API key lookup and storage (environment > OS keyring > 0600 file), shared by the CLI and MCP |
| `internal/api/` | AIDF REST client (public endpoints only) |
| `internal/ops/` | Orchestration shared by MCP and CLI (upload, run, poll, retrieve) |
| `internal/cli/` | Command table, flags, exit codes and `--json` output. `mcp.go` starts the MCP server with the same `session()` as other commands |
| `internal/tools/` | MCP tool definitions (named `tools` to avoid clashing with the SDK package `mcp`) |
| `internal/archive/` | ZIP extraction with zip-slip protection |
| `internal/useragent/` | The single `aidf/<version> (<os>/<arch>; <surface>)` User-Agent for AIDF and mirror requests |
| `plugins/aidf/` | Agent skill and plugin manifests for Claude Code and Codex |
| `docs/install/` | Per-client install, connection and update guides |
| `CONCEPTS.md` | Shared domain vocabulary |

## Rules and pitfalls

- **MCP SDK**: official `github.com/modelcontextprotocol/go-sdk` v1.x. Handler signature is
  `func(ctx, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)`. Return `nil, out, nil` and the SDK builds
  Content and StructuredContent.
- **Run trigger**: `documentIds` in `POST /api/v1/jobs/run-selected` filter on `documents.id`; pass the upload
  response's `documentId` as is.
- **No active flow**: the run API silently returns `sentCount: 0`; turn it into an explicit error.
- **Results**: return file paths, never inline bodies. Extract ZIPs with zip-slip protection. Result files are cleaned up
  after `AIDF_RESULT_TTL`.
- **Permissions**: the API key is bound to a project admin. Upload needs admin; jobs need `flow.edit_run`.
- **Secrets**: never print API keys in logs or errors.
- **Legacy names**: do not use the old name `adf`, except server-defined field names and migration guidance for the
  retired `adf-mcp` binary (`adf` registration name, `ADF_*` variables).
- **Language check**: `scripts/check-public-tree.sh` (run in CI) rejects non-English text outside `README.<lang>.md`
  and a few allowed files.

Maintainers may keep internal notes in a separate repository checked out at `private/` (git-ignored); if present it is
loaded below.

@private/CLAUDE.md
