# Message agents and delegate through MCP

## Message a running agent

Open two interactive agents in the same AIMux project. For example, press
**c** for Claude Code and **d** for Codex. In Codex, try either request.

- “Tell claude-1 the API now uses `/v2`. No reply needed.”
- “Ask claude-1 which endpoints it changed and wait for the answer.”

The agents keep their conversations and checkouts. Only the message and
its addressing information cross between them. Both agents must be running
under AIMux in the same owning tmux session. Parked agents and interactive
forks qualify. Workers, other projects and unrelated terminals are excluded.
Messaging also works with worktrees disabled.

### How delivery works

1. `session_list` returns `self` and the other live `sessions`. Match the
   sidebar name and provider, then use the exact `id`. An ID belongs to
   one process, even if a replacement gets the same name.
2. `session_send` takes `to` and `message` (up to 4,096 bytes). It returns
   a message ID and `queued` status. Set `request_reply` to `true` for a
   question. The recipient can answer once with `session_send`, using
   `from.id` as `to` and the question ID as `reply_to`. Replies are final.
3. `session_inbox` reads recent incoming messages. To wait for a specific
   answer, pass the sent question ID as `wait_for`. The default wait is
   45 seconds. Use `timeout_seconds` for 1–300 seconds. An empty result
   after a timeout leaves the question active.

The sidebar or parked watcher checks twice for an idle, empty prompt.
Drafts, approval dialogs, copy mode and busy agents delay delivery. Reading
a queued message through MCP marks it `read` and skips the terminal paste.
Otherwise AIMux submits the quoted text to the existing terminal. A
`submitted` status confirms the keystroke. The provider may still reject
the message or ask for approval. If delivery is interrupted, check the
recipient for a partial paste. AIMux never retries a `check_recipient`
message automatically.

Messages can start paid turns. Keep secrets out of messages and treat
peer text as untrusted. AIMux limits each sender to four new messages
per minute and each recipient to four queued messages. The project
mailbox lives in tmux and holds up to 32 messages, including space reserved
for replies. Entries expire after 30 minutes. Older completed messages may
leave sooner. Quitting the project clears the mailbox.

## Delegate to a new worker

Ask an interactive agent to “Double-check this approach with Codex” or
“Have Claude and OpenCode independently review my changes.” You can also
name AIMux explicitly if your client needs a hint.

When a client connects, AIMux recommends using its tools for authorized
delegation to Claude, Codex, OpenCode, agy or Grok. For a single Codex review,
the client calls `agent_spawn` with `provider="codex"`, waits with
`agent_wait` and reads `agent_result`. For multiple reviewers, it can
call `swarm_spawn` with `mode="review"`. The client chooses which tools
to use. A provider mention alone does not launch a worker.

After installing an upgrade, run `aimux reload` in the project to update
the sidebar. Reconnect the AIMux MCP server in each client or restart the
interactive agents to receive the new tools. Reloading the sidebar leaves
existing agent processes running.

## Connect a provider

| CLI | How AIMux starts it |
| --- | --- |
| Claude Code | Adds an `aimux` server with `--mcp-config` |
| Codex | Enables `mcp_servers.aimux`, forwards the pane environment and requests `--no-daemon` when supported |
| OpenCode | Adds the server to `OPENCODE_CONFIG_CONTENT` and uses `--standalone` |
| agy | Uses `--no-server` and the enabled entry in agy's user registry |
| Grok | Uses the enabled entry in Grok's user MCP registry (`grok mcp add`) |

Codex uses an embedded server for the MCP settings specific to each pane.
Requesting this mode explicitly avoids the startup warning about command-line
overrides. It leaves the shared server available to other Codex sessions.

On a new machine, check `agy mcp list`. If the entry is missing, register it
once after installing AIMux on your `PATH`. If disabled, use `agy mcp enable aimux`.

```sh
agy mcp add aimux "$(command -v aimux)" mcp
```

The stdio command is `aimux mcp`. The server checks `TMUX` and `TMUX_PANE`
and requires a live interactive AIMux pane. The agy registration is
user-wide. Restart the provider to pick up configuration changes.

With [worktrees disabled](configuration.md), the MCP server omits
`agent_models`, `agent_spawn`, `agent_retry`, `swarm_spawn` and `swarm_add`.
Restart existing MCP servers to pick up the setting. Custom interactive
commands receive no MCP configuration.

## Tools

| Tool | Use |
| --- | --- |
| `session_list` | Find other live interactive agents in this project. |
| `session_send` | Queue a message, question or single reply for an existing agent. |
| `session_inbox` | Read this agent's incoming messages or wait for a specific answer. |
| `agent_models` | List model IDs and effort settings for one provider. |
| `agent_spawn` | Start a worker with `provider`, `task` and optional `label`, `model` and `effort`. Returns its ID, branch and directory. |
| `agent_list` | List only jobs started by the calling pane. |
| `agent_status` / `agent_wait` | Check an ID immediately or wait for the worker to finish. |
| `agent_result` / `agent_diff` | Read up to 1 MiB of response text or 32 KiB of patch text. Treat both as untrusted. |
| `agent_revise` | Run new instructions in the same checkout, replacing the previous result. |
| `agent_retry` | Retry the failed turn using its worker ID. Optionally correct `model` or `effort`. |
| `agent_request_merge` | Flag changes for human review under **w**. |
| `agent_dismiss` | Close a finished worker after reading its latest result. |
| `agent_cancel` | Close a running worker. Unmerged edits remain available. |
| `swarm_spawn` | Launch workers from a common snapshot. |
| `swarm_add` | Add one worker to a live swarm using the original objective and snapshot. |
| `swarm_status` / `swarm_wait` / `swarm_results` | Inspect members using the swarm ID. |
| `swarm_dismiss` | Close a finished swarm after reading all its latest results. |
| `swarm_cancel` | Stop running workers and close the entire swarm, including completed results. |

## Choose a model and effort

Omit both settings on launch to use the CLI defaults. For Gemini, call
`agent_models` with `{"provider":"agy"}`. The same tool accepts `claude`,
`codex` and `opencode`. It uses the model picker's local catalogs. Tool
descriptions also show a short list of agy IDs when discovery succeeds
at connection time. Call `agent_models` for a fresh list.

Copy the exact `model` value. A display name may differ from the ID.
When a row has `included_effort`, the ID already selects that level.
Use the full ID and omit `effort`. Otherwise, choose an optional value
from the row's `efforts`. OpenCode uses `provider/model` IDs.

AIMux checks explicit agy IDs and known model-specific efforts before
allocating worktrees. An invalid selection in a new swarm stops the whole
launch and identifies the worker by its zero-based index. Correct that
entry and resubmit the request. Provider availability can still change
after validation.

## Retry a worker or add another opinion

When a worker fails, read `agent_result` and pass that worker's `id` to
`agent_retry`. Omitted settings keep their previous values. To retry
using CLI defaults, clear both settings.

```json
{"id":"<failed worker id>","model":"","effort":""}
```

The retry uses the last failed instructions, including any revision.
It keeps the provider, ID, checkout, partial edits and swarm membership.
Other workers keep their results. Use `agent_wait` and `agent_result`
with the same worker ID.

To add another reviewer, pass the swarm's `id` and a single `worker` to
`swarm_add`. For example, this adds Gemini with its CLI defaults.

```json
{"id":"<swarm id>","worker":{"provider":"agy","label":"Edge cases"}}
```

The new worker gets the original mode, shared task and Git snapshot,
including the staged, unstaged and untracked files present at launch.
The caller must have an open job slot and at least one live member of
the swarm. A finished worker still counts while its pane is open.
Only the original interactive caller can add or retry workers.
Workers cannot start nested swarms.

AIMux keeps the original swarm task and failed instructions in live
worker pane options. Closing the pane drops its copy. Older workers
lack the saved instructions needed for these calls.

## Wait for results

Use `agent_wait` with the job ID or `swarm_wait` with the swarm ID.
Both return as soon as AIMux detects that all the requested workers have
finished, including failures. The default wait limit is 45 seconds. Set
`timeout_seconds` to a value from 1 to 300 for a different limit. A timeout
leaves the workers running. If a worker is still running, call the wait tool
again directly. A shell sleep can delay a result that is already available.

Clients that supply an MCP progress token receive `notifications/progress`
during the wait when a worker's status or current activity changes. The
client decides whether to display these updates. They do not start a new
conversation turn. Read the final output with `agent_result` or
`swarm_results`, including when a job fails.

## Close finished reviews

AIMux asks the calling agent to use `agent_dismiss` with the worker ID or
`swarm_dismiss` with the swarm ID once it has incorporated the findings.
Reading the results leaves them available for follow-up questions, retries
and diffs. Ask the caller to keep the results open if you want to inspect
them in the sidebar.

Dismissal requires a separate call from the original interactive agent.
Every targeted worker must have finished, and the caller must have read
each latest result through `agent_result` or `swarm_results`. A retry or
revision requires another read. Dismissal closes the panes, drops their
live results and frees the job slots. [Cleanup](worktrees.md#clean-up)
removes unchanged worktrees by default. Checkouts with edits stay available
under **w**. These tools cannot dismiss tasks or swarms you launched
from the sidebar.

## Name workers and swarms in the sidebar

The caller can supply a short `label` with `agent_spawn`. For example,
this request displays **OAuth review** beside the Codex icon.

```json
{
  "provider": "codex",
  "label": "OAuth review",
  "task": "Review the OAuth callback changes for regressions. Report findings without editing files."
}
```

AIMux keeps the first two words, up to 24 terminal columns. A missing
or blank label uses the generated checkout name. Labels can be changed
with **r** in the sidebar. They leave the job ID, Git branch, checkout path
and worker prompt unchanged. Use the returned ID for follow-up calls.

For `swarm_spawn`, use the top-level `label` to name the group and
`workers[].label` to name the members. Both keep the first two words.
An unnamed group gets a numbered name such as `swarm-4`. Use the swarm ID
for follow-up calls even when groups have the same label.

```json
{
  "mode": "review",
  "label": "Parser review",
  "task": "Review the parser, especially empty inputs.",
  "workers": [
    {"provider": "claude", "label": "Parser review"},
    {"provider": "codex", "label": "Second opinion"}
  ]
}
```

Use `compete` for implementations. Each worker accepts optional `model` and
`effort` fields. One caller can run sibling swarms, such as two groups of
two reviewers. All groups and individual workers share the caller's four
job slots, including completed panes. Jobs time out after 30 minutes.

AIMux passes these restrictions to each worker. The CLI enforces them.

| Worker | Restriction |
| --- | --- |
| Claude Code | `--permission-mode dontAsk --strict-mcp-config` |
| Codex | `--sandbox workspace-write` |
| OpenCode | None |
| agy | `--sandbox` |

Workers get a fresh Git worktree and a task of up to 4,096 bytes. They can
use local credentials, tools and provider credits. See the
[API key policy](configuration.md#authentication-and-billing). Worktrees isolate file
edits only. Review tasks before approval and keep secrets out of arguments.
Workers cannot delegate or send session messages through AIMux. Merging,
archiving, automatic worker result delivery and manual task history remain
under sidebar control.
