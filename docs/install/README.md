# Installing per client

Follow the guide for your client to install `aidf`, log in, and then connect the plugin or the MCP server.

| Client | Plugin (Skill) | MCP tools | Guide |
|---|:---:|:---:|---|
| Claude Code | Yes | Yes | [claude-code.md](claude-code.md) |
| Codex CLI | Yes | Yes | [codex.md](codex.md) |
| Claude Desktop · Code tab | Yes | Yes | [claude-code.md](claude-code.md) |
| Claude Desktop · Chat | No | Yes | [claude-desktop.md#chat](claude-desktop.md#chat) |
| Claude Desktop · Cowork | No | Yes | [claude-desktop.md#cowork](claude-desktop.md#cowork) |
| Cursor | No | Yes | [cursor.md](cursor.md) |
| Other stdio MCP clients | No | Yes | [other-clients.md](other-clients.md) |

## Choosing what to connect

Agents that run a shell on your computer (Claude Code, Codex, and the Code tab in Claude Desktop) only need the plugin (or the same skill installed with `aidf skill install`). The agent runs commands such as `aidf parse` itself
and reads the `--json` output and exit codes to judge the result. Register the MCP server for clients without such a shell (Chat and Cowork in Claude Desktop, Cursor) or when you prefer tool calls.
Cowork runs commands in a separate Linux VM without your `aidf` and login, so the plugin does not work there.
You can use both at once; the CLI and the MCP server share the same key and settings.

All commands are in the [CLI guide](../cli.md), and the MCP tool list is in the [MCP guide](../mcp.md).
