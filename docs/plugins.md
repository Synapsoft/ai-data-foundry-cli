# aidf plugin packaging and verification

For installing, updating, and removing the plugin, see the client guides: [Claude Code](install/claude-code.md) · [Codex CLI](install/codex.md)

Both hosts share the skill in `plugins/aidf/skills/aidf/` and each uses its own manifest.
The plugin contains no API key, no aidf binary, no MCP server, and no always-on hooks. The skill runs the `aidf` CLI in a shell.
The marketplaces are `.claude-plugin/marketplace.json` (Claude Code) and `.agents/plugins/marketplace.json` (Codex), both named `synap-aidf`.
In both Claude Code and Codex, actual CLI runs are subject to the host's existing approval, file access, and network policies.
The skill itself does not bypass permissions or pre-approve all shell commands.

## Trying an edited skill

To try the skill from the current checkout in a single session, run this from the repository root:

```sh
claude --plugin-dir ./plugins/aidf
```

## Building distribution files

Requires Python 3.10 or later and no external Python packages:

```sh
python3 packaging/build-plugins.py
```

- `dist/plugins/aidf-claude_0.2.0.zip`: Claude manifest and the shared skill
- `dist/plugins/aidf-cowork_0.2.0.plugin`: same contents as the Claude ZIP, in the format Claude Desktop Cowork installs. Cowork runs the skill's shell commands in a separate Linux VM that has no `aidf` or login, so user guides point Cowork users to the MCP server instead ([claude-desktop.md](install/claude-desktop.md#cowork))
- `dist/plugins/aidf-codex_0.2.0.zip`: portable manifest, Codex-compatible manifest, and the same skill
- `dist/plugins/checksums.txt`: SHA-256 of the three packages

The ZIP root is the plugin root. The marketplace, the rest of the repository, and evaluation fixtures are not included.
The Claude ZIP can be loaded with `claude --plugin-dir /absolute/path/aidf-claude_0.2.0.zip`.
The Codex CLI install flow ([codex.md](install/codex.md)) targets a marketplace directory, so do not pass the ZIP straight
to `plugin add`. Extract the Codex plugin into a local source of a distribution marketplace and install it from there.
This build does not upload anything publicly or store accounts.

The same inputs produce the same ZIPs. To change the version or description, edit `plugins/aidf/plugin.json` and
refresh the compatible manifests with `python3 packaging/build-plugins.py --sync`.
CI rejects stale manifests, skill mismatches between packages, and missing or escaping references.
When the skill or the CLI contract changes, bump the plugin version and recheck the supported host versions.
The user-side update commands are in the "Update and uninstall" section of each install guide: `plugin update` for Claude Code,
`plugin remove` followed by `plugin add` for Codex CLI.

## Verification

```sh
python3 packaging/build-plugins.py --check
python3 -m unittest discover -s packaging -p 'test_plugins.py'
python3 -m unittest discover -s evals/aidf -p 'test_*.py'
claude plugin validate plugins/aidf --strict
python3 packaging/check-plugin-hosts.py --report dist/plugins/host-checks.json
```

The last command performs real marketplace registration, installation, and activation in a temporary `CLAUDE_CONFIG_DIR`/`CODEX_HOME`
(for Claude, it uses a temporary marketplace pointing at the plugin in this checkout instead of `releases`)
and checks the skill inventory on both sides (Codex uses the app-server's `skills/list`).
It does not change your own plugin settings. Seeing the skill in the list is not evidence that a model actually
selects the skill and follows its instructions.
Listing review for a public directory (license, icon, and so on) is outside the scope of this local package check.

See the [evaluation guide](../evals/aidf/README.md) for model behavior evaluation and what remains to be verified.
The initial implementation follows the development CLI contract in this repository. Host loading checks and paid parsing and quality checks
against a real AIDF server are separate, and are done in a dedicated project before production release.

Official formats: [Claude plugins](https://code.claude.com/docs/en/plugins/create),
[OpenAI plugin packages](https://developers.openai.com/plugins/build/plugins).
