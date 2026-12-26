# AIMux

[![Check AIMux](https://github.com/varunshoor/aimux/actions/workflows/check.yml/badge.svg)](https://github.com/varunshoor/aimux/actions/workflows/check.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Run several coding agents in one project from a single tmux sidebar.**

AIMux keeps [Claude Code](https://github.com/anthropics/claude-code),
[Codex](https://github.com/openai/codex), [OpenCode](https://opencode.ai) and
agy (Google's Antigravity CLI, for Gemini models) in real tmux panes. See
which agents are working, waiting for you or done, and switch between them
with the arrow keys.

![AIMux in a terminal. The sidebar lists Claude, Codex and OpenCode agents and a two-worker review swarm with live status. The selected Claude session fills the pane on the right.](docs/screenshot.png)

<sub>The real AIMux interface, running stand-in agents in a demo project.</sub>

- **Real terminals.** Each CLI keeps its own interface, scrollback and shortcuts.
- **Isolated worktrees.** Give an agent its own Git checkout, review the diff
  and apply only the files you choose.
- **Forks and handoffs.** Branch a conversation, or continue it with another provider.
- **Swarms.** Send one task to two to four workers and compare the results.
- **Agents that talk.** A built-in MCP server lets running agents message each
  other and delegate work.
- **Billing guardrails.** Known API keys are withheld by default, so agents use
  your subscriptions unless you opt in.

> **Status:** early software. CI runs the full test suite on macOS and Linux
> with tmux 3.8a and stand-in CLIs.

## Requirements

- macOS or Linux
- tmux. 3.8a is the tested version. Linux distributions often package an older
  one, which may lack options AIMux needs.
- Go 1.25 or later to build
- At least one signed-in CLI on your `PATH`: `claude`, `codex`, `opencode` or `agy`
- Git, for worktrees and swarms
- Optional: `sqlite3` and `lsof`, for Codex history and token counts

## Install

```sh
go install github.com/varunshoor/aimux@latest
```

This installs to `$(go env GOPATH)/bin`, which needs to be on your `PATH`.
Or build from source, which installs to `~/.local/bin`:

```sh
git clone https://github.com/varunshoor/aimux.git
cd aimux
make install
```

Run `aimux doctor` inside tmux to check your tmux version, CLIs and logins.

## Quick start

```sh
cd your-project
aimux
```

AIMux starts tmux if needed and opens your default agent. No plugin, font or
configuration file is required. Inside an existing tmux session, it opens a
window there instead. Use one tmux session per project.

| Key | Action |
| --- | --- |
| **n** | Start an agent. **Space** in the picker gives it a new Git worktree. |
| **↑** / **↓** | Preview agents |
| **Enter** | Focus the selected agent |
| **Ctrl+b** then **←** | Return to the sidebar, on stock tmux |
| **?** then **Tab** | Show every shortcut |
| **Ctrl+C** | Leave the sidebar and keep agents running. Run `aimux` to return. |
| **q** | Stop this project's agents, after confirmation |

## Workflows

| I want to… | Key | What happens |
| --- | --- | --- |
| Resume a conversation | **u** | Choose a provider and a saved conversation for this directory. |
| Inspect token usage | **U** | View a token usage timeline across **7d**, **30d**, **90d**, **180d**, and **all-time** (also `aimux usage`, `aimux usage import-t3`). |
| Try a different approach | **f** | Fork the conversation, in a new worktree by default. |
| Switch providers | **h** | Review the context and hand off in the same checkout. |
| Delegate a task | **t** | Give one worker a self-contained instruction. |
| Compare several workers | **s** | Run two to four workers from the same Git snapshot. |
| Return a result | **b** | Choose an agent, then review the outgoing message. |
| Bring changes back | **m** / **w** | Review files, or manage every worktree in the repository. |
| Close an agent | **x** | Remove its unchanged worktree, or [choose what to keep](docs/worktrees.md#clean-up). |

Agents can do this too. With Codex and Claude Code open in one project, ask
Codex: “Ask claude-1 which API version it's using and wait for its reply.”
See [session messaging](docs/mcp.md#message-a-running-agent).

## Billing

AIMux removes known provider API keys from the agents it starts and blocks
API-key logins it detects. To allow API billing for a provider, add it to
`~/.config/aimux/config.toml`:

```toml
[billing]
allow_api_keys = ["codex"]
```

This is a guardrail, not a spending cap. See
[authentication and billing](docs/configuration.md#authentication-and-billing).

## Limitations

- **Worktrees are not a sandbox.** They separate file edits. Agents still run
  with your permissions, credentials and network access. Use trusted
  repositories and review diffs before applying them.
- New worktrees don't include ignored files such as `.env` or `node_modules`.
- Agent status is partly read from terminal output, so a CLI update can break it.
- Desktop notifications are macOS only. Linux uses tmux alerts and the inbox.

## Documentation

- [tmux, navigation and notifications](docs/tmux.md)
- [Fork, hand off and integrate changes](docs/worktrees.md)
- [Tasks, swarms and automatic replies](docs/tasks.md)
- [MCP setup and tools](docs/mcp.md)
- [Configuration, providers and troubleshooting](docs/configuration.md)

## Contributing

Bug reports and pull requests are welcome. [CONTRIBUTING.md](CONTRIBUTING.md)
covers the architecture and tests. Report vulnerabilities
[privately](SECURITY.md).

## License

[MIT](LICENSE)
