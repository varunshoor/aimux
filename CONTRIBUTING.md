# Working on AIMux

Run `make test` while iterating. Before submitting a change, run `make check`
for formatting, vet and the race detector. Use `make smoke` for terminal,
provider or lifecycle changes. The smoke suite starts a private tmux server
and a pseudo-terminal with fake providers. It makes no model requests.

Use Go 1.25+, Git, SQLite, Python 3.9+ and tmux. Run tests from the repository
root. The macOS setup uses tmux 3.8a. Run `make` to build `bin/aimux` or
`make install` to install it in `~/.local/bin`. Override `PREFIX` or `BINDIR`
for another destination. To update a running sidebar, finish edits first
and run `aimux reload` in its project after installation. Inside tmux,
`make reload` combines the build, install and reload steps for that session.
`make clean` removes local build outputs and leaves the installed binary alone.

## Find the right package

`main.go` dispatches the CLI, MCP server, worker and cleanup hook. The
implementation lives under `internal/`. Tests sit beside the code they cover.

| Package | Responsibility |
| --- | --- |
| `config` | XDG configuration, defaults and validation |
| `ui` | Bubble Tea event loop, sidebar, dialogs, inbox and notifications |
| `session` | Discover, create, swap, park and close project panes |
| `agent` | Pane identity, fork lineage and activity observations |
| `provider` | CLI arguments, models, usage, history and transcript formats |
| `delegate` | Worker lifecycles, tasks, swarms, result submission and MCP tools |
| `worktree` | Git snapshots, changes, integration, archive and recovery |
| `tmux` | Execute tmux commands and validate server identifiers |
| `termtext` | Read prompts and sanitize terminal text |
| `store` | Resolve paths and atomically replace private JSON files |
| `testutil` | Build disposable Git fixtures for tests |

## Preserve these guarantees

- Resolve ownership by tmux session and pane IDs. Recheck before closing
  a process or submitting text. Previewing an agent keeps sidebar focus.
- Keep provider-specific flags and parsers out of the event loop. Test
  argument lists and sanitized sample output without real credentials.
- Treat task records, pane options and worktree snapshots as persistent
  formats. Check compatibility with a running sidebar when changing them.
- Test Git changes with dirty parent checkouts, partial staging and stale
  reviews. Require approval for merges and discards. Restrict automatic
  cleanup to [verified worktrees and archives](docs/worktrees.md#clean-up).

For a UI bug, include the tmux version, terminal size, key sequence and
whether the pane was zoomed. Redact prompts, paths and provider output.

## Portability and local release builds

The [check workflow](.github/workflows/check.yml) runs both test targets
on macOS and Linux. The smoke suite uses private configuration and data
directories. It checks stock tmux with a restricted PATH before exercising
the direct prefix shortcuts with [config.example.toml](config.example.toml).

When adding a provider, implement `provider.Interactive` and the capabilities
that provider actually supports. Capture only relevant option names from
the CLI and subcommand `--help` output in `internal/provider/testdata`.
Record the version in the fixture and [capability table](docs/configuration.md).
Keep user paths, credentials and real prompts out of fixtures.

Run `make dist VERSION=v0.1.0-dev` to cross-compile local macOS and Linux
binaries for amd64 and arm64. Verify them with
`(cd dist && shasum -a 256 -c SHA256SUMS-v0.1.0-dev)`. The version defaults
to `dev`. This target only creates files under `dist/`.
