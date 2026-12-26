# Configure AIMux

AIMux reads `$XDG_CONFIG_HOME/aimux/config.toml`. If the variable is empty
or relative, it uses `~/.config/aimux/config.toml`, including on macOS.
A missing file uses the defaults. To change just the startup provider and
width, create the directory and save this partial file.

```toml
[general]
default_provider = "codex"
sidebar_width = 32
```

The [full example](../config.example.toml) opts into Nerd Font icons.
With no TOML, sourcing `aimux.tmux.conf` also selects these icons and red
unread markers. A TOML file takes precedence and omitted settings use the standard defaults. Run `aimux reload` from
the project session after editing. A running CLI keeps its arguments and
working directory. The configured width applies when creating a split or
rejoining a parked pane. Resize a live split with tmux.

## Preferences

| Setting | Default | Accepted values and effect |
| --- | --- | --- |
| `general.default_provider` | `claude` | A built-in ID or custom provider name. Falls back to Claude, then offers installed choices. |
| `general.sidebar_width` | `28` | Integer from 12 to 60 terminal columns. |
| `general.typing_guard` | `true` | With agents open, catch rapid sidebar typing and pastes in a local draft. Set to `false` for immediate single-key shortcuts. Arrow keys stay immediate either way. |
| `general.icons` | `unicode` | `unicode`, `ascii` or `nerd`. ASCII uses simple borders and symbols. User text retains its original characters. |
| `theme.selection` | `reverse` | `reverse` or `underline`. Both keep selection visible without colour. |
| `theme.shortcut` | `magenta` | Keyboard shortcuts in the sidebar, dialogs and help. |
| `theme.accent`, `theme.activity` | `cyan` | Headings and dialog borders, or working and active indicators. |
| `theme.unread`, `theme.error` | `red` | Unread markers and errors. |
| `theme.warning`, `theme.success` | `yellow`, `green` | Approval prompts, shared checkouts and warnings, or checked options, isolated worktree icons and successful results. |
| `worktrees.enabled` | `true` | When false, the **n** picker hides the worktree toggle. New interactive forks and single tasks share the current checkout. Swarms and MCP spawning require isolation and are disabled. Existing worktrees remain accessible. |
| `worktrees.auto_cleanup` | `true` | [Remove unchanged interactive worktrees on **x** and prompt for changed ones](worktrees.md#clean-up). Also remove unchanged review and delegated checkouts, archive integrated work and expire verified recovery copies. Set to `false` for manual cleanup only. |
| `worktrees.archive_retention_days` | `7` | Whole days from archival, at least 1. Shortening this can make existing safe archives eligible at the next project startup. |
| `billing.allow_api_keys` | `[]` | Built-in provider IDs allowed to inherit API credentials for interactive agents and workers. |
| `workers.claude_use_api_key` | `false` | Set to `true` to pass the inherited `ANTHROPIC_API_KEY` to Claude workers. This can incur API charges. |
| `notifications.native` | `true` | Allow macOS banners for background terminals. |
| `notifications.tmux` | `true` | Show transient tmux alerts. Inbox state and status counters are tracked independently. |
| `compaction.enabled` | `true` | Automatically send `/compact` to idle agents above `threshold_percent` and inject `AGY_CLI_AUTO_COMPACT_OVERRIDE` for `agy`. |
| `compaction.threshold_percent` | `80` | Context utilization percentage (10–99) that triggers auto-compaction. |
| `compaction.max_context_tokens` | `200000` | Fallback context window budget used when a provider does not expose a model-specific ceiling. |
| `compaction.agy_override` | `""` | Optional explicit `AGY_CLI_AUTO_COMPACT_OVERRIDE` value (e.g. `"80%"` or `"300K"`). Defaults to `<threshold_percent>%`. |
| `compaction.auto_compact_on_handoff` | `true` | Summarize long transcripts into a structured compaction checkpoint when switching context or handing off. |
| `compaction.max_handoff_bytes` | `6000` | Maximum byte budget (512–32768) for compacted handoff context. |
| `agy.auto_switch` | `true` | Automatically rotate to the next healthy `agy` account (carrying compacted context for interactive panes and retrying workers) when quota limits are hit. |
| `agy.switch_threshold_percent` | `5` | Remaining quota percentage (0–50) at or below which an `agy` account is treated as exhausted. |
| `agy.active_account` | `"default"` | Preferred `agy` account profile name. |

Colours accept `default`, `black`, `red`, `green`, `yellow`, `blue`, `magenta`,
`cyan`, `white` or a quoted hex value such as `"#dc2626"`. Named colours
follow the terminal palette. For a light theme, try a blue accent.
Set `shortcut = "default"` under `[theme]` to keep shortcuts bold in the
terminal's normal text colour.

## Providers

AIMux looks up executable names on PATH. The model picker preserves the
most recent available project choice. The table lists the CLI versions
used to capture option names for the tests. The smoke suite uses stand-ins
and makes no model requests. Minimum versions have yet to be established.

| ID | Help fixture | Quick key | Native fork | Saved transcript and usage |
| --- | --- | --- | --- | --- |
| `claude` | 2.1.355 | **c** | Yes, with a thread ID | Local JSONL |
| `codex` | 0.179.0 | **d** | Yes, with a thread ID | SQLite and rollout files |
| `opencode` | 2.6.7 | **o** | Reviewed handoff | SQLite `opencode.db` (`session_v2`/`session_message`/`session_part`) + export fallback |
| `agy` | 1.6.4 | **a** | Reviewed handoff | Local `transcript.jsonl` + `lsof` thread detection + `agy usage --json` |
| `grok` | 2.0.25 | **g** | Yes, with a thread ID | `grok export` Markdown + `grok usage` |

All five built-ins support interactive launch, resume, model selection,
worker execution, transcripts, token usage, `/compact` auto-compaction and [MCP](mcp.md). Effort options depend on the model.
OpenCode opens the full UI for the CLI default and mini for a chosen model.
agy and Grok use enabled AIMux entries in their user MCP registries. When native fork
is unavailable, review the proposed excerpt before sharing it.

### Multiple `agy` accounts and limit failover

AIMux can rotate across multiple isolated `agy` accounts when one hits its
5-hour or weekly quota limit. Each additional account gets its own isolated
`$HOME/.gemini` directory under `$XDG_DATA_HOME/aimux/accounts/agy/<name>`
while symlinking your host dotfiles (`.gitconfig`, `.ssh`, `.npmrc`, etc.)
and copying `mcp_config.json` so tools and AIMux MCP continue to work.

```sh
aimux accounts add work          # create profile and run `agy login`
aimux accounts add personal      # add another backup account
aimux accounts list              # inspect live 5h/weekly remaining quota
aimux accounts use work          # switch the default account
aimux accounts next              # rotate to the next healthy account
```

Inside the sidebar, press **A** to open the live `agy` account switcher, view
remaining quota across accounts, or press **s** to hot-swap an `agy` pane to
another account while carrying over a compacted conversation checkpoint. When
`agy.auto_switch = true`, AIMux also rotates automatically if an interactive
`agy` pane or worker hits a quota limit.

### Authentication and billing

AIMux filters known provider API credentials from the environment of all
four built-ins. This includes interactive agents, resumes, forks, single
tasks, MCP jobs, revisions and swarms. It leaves your shell, tmux server
and custom commands alone. Your subscription or credits still cover each
agent's own usage.

Run `aimux doctor` in the project session to see login sources and the
effective API policy. AIMux checks status with the filtered environment.
It blocks a detected API login and warns when it cannot identify the login
source. A successful agy sign-in appears as **Google account** without a
billing warning. This identifies the login method only. Signed-out workers
stop before submitting the task. An interactive
CLI can still open for sign-in. For example, run
`env -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN claude auth login`
to sign in to Claude without those credentials.

A warning does not guarantee free usage. OpenCode can choose credentials
per model, and a CLI can load settings, credentials or paid overages after
launch. Check the provider's own billing controls to cap spending.

For intentional API use, list only the providers you want to enable in
`~/.config/aimux/config.toml`. This example enables Codex alone.

```toml
[billing]
allow_api_keys = ["codex"]
```

OpenCode can use keys for multiple vendors when enabled. AIMux reads
`OPENCODE_CONFIG_CONTENT` from the tmux server's environment, not from the
shell that opened the sidebar. The
`[workers]` setting `claude_use_api_key = true` allows API billing for
Claude workers only. Keep keys out of the TOML file.

After an upgrade, reload the sidebar and restart existing agents and
workers to use the new code. New worker processes recheck the file for
every revision.

### Custom commands

Use a separate table for each interactive program. Names start with a
lowercase letter and allow up to 32 lowercase letters, digits, underscores
or hyphens. Built-in names are reserved.

```toml
[providers.assistant]
executable = "my-cli"
args = ["--profile", "work laptop"]
```

Use a command name on PATH or an absolute executable path. Arguments are
passed literally, without shell expansion. Press **n** and **Enter** on
the custom entry, or set `general.default_provider` to `"assistant"`.
Custom programs support pane switching, renaming, parking and closing.
They receive no provider flags, prompts, model settings or MCP setup.

## Upgrade and troubleshoot

1. Upgrade with `make install`. Run `aimux version` and `aimux doctor` in tmux.
   Doctor checks CLI login status, executable availability and tmux commands without starting
   agents, reading conversations or printing configuration contents.
2. Finish sidebar edits and run `aimux reload` in each open project.
   Model choices, tasks and recovery records stay under
   `$XDG_DATA_HOME/aimux`, normally `~/.local/share/aimux`. Leave these
   files in place. Reopen parked projects with `aimux open`.
3. For a missing provider, check `command -v codex` or the equivalent
   in the shell that runs AIMux. After updating PATH, run `aimux reload`.
   A configuration error from `aimux open` identifies the file and setting.
4. If Codex history or token counts are unavailable, check for `sqlite3`.
   `lsof` helps locate a live Codex thread. Neither tool is needed for
   interactive launch. If a dialog fails, inspect the tmux feature checks
   and compare your version with the tested version in the README.
