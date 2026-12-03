# Contributing to aidf

Thanks for your interest in improving aidf. Bug reports, documentation fixes and pull requests are welcome.

## Before you start

- **Bugs and feature requests**: open a [GitHub issue](https://github.com/Synapsoft/ai-data-foundry-cli/issues).
  Include `aidf version --json`, your OS, the command you ran and its output. Remove API keys and private data.
- **Security problems**: do not open an issue; follow [SECURITY.md](SECURITY.md).
- **Larger changes** (new commands, new MCP tools, behavior changes): open an issue first so we can agree on the
  design before you spend time on it. aidf calls only AIDF's public REST API, so a feature may also depend on the
  server.

## Development setup

Requirements: Go 1.26, Python 3.13 (packaging and eval scripts), Git.

```bash
git clone https://github.com/Synapsoft/ai-data-foundry-cli.git
cd ai-data-foundry-cli
go build ./...
go test ./...
```

Build a local binary with `CGO_ENABLED=0 go build -o aidf ./cmd/aidf`. Point it at a test deployment with
`aidf config set base_url <url>` or `AIDF_BASE_URL`, and use a key from a test project.

[CLAUDE.md](CLAUDE.md) describes the repository layout and the rules that coding agents (and humans) should follow.

## Checks

CI runs these on every pull request; run them locally before you push:

```bash
gofmt -l .                       # must print nothing
go vet ./...
go test -race ./...
bash scripts/check-public-tree.sh
python3 packaging/build-plugins.py --check
python3 -m unittest discover -s packaging -p 'test_plugins.py'
python3 -m unittest discover -s evals/aidf -p 'test_*.py'
bash packaging/publish_test.sh
```

## Guidelines

- **English only.** Code, comments, CLI/MCP messages, docs and commit messages are written in English. The only
  translated files are `README.<lang>.md`. `scripts/check-public-tree.sh` enforces this.
- **Keep docs in sync.** `docs/cli.md` and `docs/mcp.md` describe the user-facing contract. When you change a command,
  flag, exit code, JSON field or MCP tool, update them in the same pull request. `internal/cli/docs_test.go` checks
  that commands and links in the docs exist.
- **Add tests** for behavior changes. Tests use local fake servers; they must not call a real AIDF deployment.
- **Skill and plugin changes** go in `plugins/aidf/`; run `python3 packaging/build-plugins.py --check` after editing.
- **Never log or print API keys**, and keep result handling path-only (no inline document bodies in MCP responses).
- Keep pull requests focused. Write commit messages in the imperative mood ("Add folder cursor to run_documents").

## Pull requests

1. Fork the repository and create a branch from `main`.
2. Make your change with tests and docs.
3. Run the checks above.
4. Open a pull request describing what changed and why, and how you tested it.

A maintainer will review it. We may ask for changes or suggest a different approach to fit the project's direction.

## License

aidf is licensed under the [Apache License 2.0](LICENSE). By submitting a contribution, you agree that it is licensed
under the same terms (section 5 of the license).
