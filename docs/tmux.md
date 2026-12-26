# tmux setup

Run `aimux` or `aimux open` from the project directory in any interactive
terminal. You need tmux installed on your `PATH`. AIMux starts the server
if needed and attaches to a dedicated session for that directory. Session
names include the folder name and a short hash of its resolved path.
Symlinks to the same directory reopen the same session. Two projects with
the same folder name stay separate. AIMux leaves unrelated sessions alone.

Inside tmux, the same command opens or focuses a window in the current
session. Use `aimux sidebar` only for a dedicated tmuxinator window.

`aimux open` works with your existing pane bindings. On stock tmux,
**Ctrl+b Left** focuses the sidebar and **Ctrl+b z** toggles zoom. The
sidebar itself accepts **[** and **]** to cycle agents. From inside an
agent, use the full shortcuts shown under **?** in the tmux section.
Opening a project
does not change your key tables.

Press **n** in the sidebar, then **Space** to toggle **New Git worktree**.
Press **Enter** to launch with the saved settings or use **c**, **d**, **o**
or **a** in the picker to choose a model first. The toggle starts off each
time you open the picker. The same letters pressed directly in the sidebar
always start an agent in the project directory.

## Switch away from a dialog

AIMux draws a centered dialog over a dimmed snapshot of the project.
The sidebar temporarily zooms to draw it. The agent keeps running while
the background stays still. Small terminals use the whole pane.

Use your regular tmux shortcuts to change windows or sessions.
With the stock prefix, **Ctrl+b w** opens the window list and
**Ctrl+b s** opens the session list. Return to the project's `aimux` window
to pick up where you left off. Closing the dialog restores the previous
pane and zoom. If you launched from a zoomed agent, the new agent stays
zoomed.

The global inbox opens in a temporary `aimux-inbox` window. Switch back to
that window to continue browsing, or press **Esc** in the inbox to close it.
Drafts live in the running pane. Finish them before reloading the sidebar
or closing the project.

## Optional shortcuts

Install `aimux` on your `PATH` first. For the standalone setup, add the following to
`~/.tmux.conf` after your usual bindings. Adjust the checkout path.

```tmux
source-file /path/to/aimux/portable.tmux.conf
```

For [TPM](https://github.com/tmux-plugins/tpm), add this line. The plugin only
loads shortcuts, so install the `aimux` binary separately.

```tmux
set -g @plugin 'varunshoor/aimux'
```

The entry point is the executable [aimux.tmux](../aimux.tmux). With a local checkout you can also run it directly inside tmux.
Use one setup method. Both load the [aimux key table](../keys.tmux.conf).

Press your prefix, then **A**, then one of the keys below. If **A** is
already bound, AIMux leaves it alone. To choose another activation key,
set `set -g @aimux-key F12` before loading the plugin. Set it to `off` and
reload to remove AIMux's activation key. The rest of the prefix table,
including normal copy and paste, stays intact.

| After your prefix and the activation key | Action |
| --- | --- |
| **s** / **w** | Browse sessions or windows with parked agents hidden |
| **c** | Show the open or parked sidebar and leave zoom |
| **n** | Open the agent picker, even from a zoomed agent |
| **[** / **]** | Cycle agents while keeping zoom |
| **Enter** | Return to the previous agent |
| **i** / **I** | Visit the next local alert or open the server-wide inbox |

### Agent activity in the pickers

The **s** and **w** pickers show counts beside each project session and
its AIMux window. The counts include parked agents. Other windows keep
their usual descriptions, and zero counts are hidden.

| Indicator | Meaning |
| --- | --- |
| Cyan spinner | Agents working |
| Red question mark | Unread requests for input or errors |
| Green dot | Unread completions |

The selected row uses tmux's highlight color. The symbols and numbers
remain visible. ASCII mode uses **~**, **?**, and **\***.

To update an existing server, source the same bindings file you already
use. For the direct prefix shortcuts, run `tmux source-file /path/to/aimux/aimux.tmux.conf`.
For the optional key table, source `portable.tmux.conf` or reload the TPM plugin.
These changes take effect the next time you open a picker.

## Direct prefix shortcuts

[aimux.tmux.conf](../aimux.tmux.conf) provides the shortcuts above without
**A**. It is an opinionated setup that replaces nine prefix bindings
server-wide, including copy mode and new window. Its fallbacks assume a
`claude` window and one-based panes. Prefer the key table above unless you
want this. Source the file from your tmux configuration once. Use `aimux` to open a project and
`aimux reload` to refresh the sidebar after an upgrade.

## Optional tmuxinator and Powerline setup

Insert this entry second under `windows`. Use `exec` so closing the sidebar
also closes its pane. A running session keeps its existing layout.

```yaml
  - aimux: exec aimux sidebar
```

The window and pane labels stay lowercase. A Powerline theme can read
`@aimux_active` for the preview name and `@aimux_counts` for session
activity. The three colon-separated counts are working agents, unread
requests or errors, and unread completions. A status command containing
`AIMUX_COUNTS=` suppresses the fallback badge. Otherwise AIMux temporarily
prefixes `status-right` while alerts are pending and restores the previous
setting after the last alert is read. For example, a window label can
show `aimux · claude-1` for the highlighted agent.

## Navigate

Use **c**, **d**, **o**, **a** or **g** to launch Claude, Codex, OpenCode, agy or Grok.
**n** opens the picker. Use **→** to choose a model, then **→** again for
effort when available. **/** filters models and **i** accepts a model ID.
**Enter** accepts the current choice. **←** goes back. Each provider's last
selection is saved per project directory. Choose **CLI default** to reset.

Generated conversation headings use one or two words joined by a hyphen,
up to 20 terminal columns. For example, “Fix the parser” becomes
`fix-parser`. Press **?** on the group to see its original title.
Names you set with **r** keep their spacing and capitalization.

Agents with workers use a bold name in the theme's accent color. Each
standalone worker and each ⚡ swarm appears under the agent that launched
it. Swarm members sit one level deeper. Press **Space** on a swarm to
fold just its members and keep the progress count visible. Interactive
forks and handoffs stay at the same level as the original agent. If the
parent exits, its workers stay visible in the conversation.

**r** renames an agent or group. **Space** folds a group. **?** shows the
checkout, status, process and available usage. **Tab** switches to keys.
A filled dot, question mark or error symbol marks unread activity. Press **i** to visit it. Status
and title detection use terminal output and may miss unfamiliar layouts.

A short tmux alert appears even when zoomed. With `focus-events on`, macOS
can show a banner while attached terminals are in the background. Banners
include project and agent names. Prompt text and results stay out of them.

## Leave and return

- In a session AIMux started for you, **Ctrl+C** in the sidebar detaches
  and returns to the shell. Run `aimux` again from the same directory to
  resume. With multiple clients attached, use tmux's own detach binding
  (**Ctrl+b d** by default) to detach just your terminal.
- In a session you started, **Ctrl+C** in the sidebar parks agents.
  Reopen with `aimux open`.
  The shared `_aimux` session holds hidden panes tagged with the owning
  session ID. The AIMux pickers hide this session, but `tmux ls` still lists it.
  Killing it would stop parked agents across projects.
- **q** closes this project's agents and workers. Idle agents count as live.
  Only **y** confirms. **Enter**, **n** or **Esc** cancels. When AIMux
  started the session and owns its last window, quitting closes that
  session too. Other windows stay open.
- Killing the project session also stops its parked processes through a
  session-close hook. [Worktree cleanup](worktrees.md#clean-up) preserves
  unmerged edits. Task history and provider transcripts remain.
  Starting again opens a fresh conversation. Use **u** to resume by ID.
- After a build, `aimux reload` replaces the verified sidebar process.
  Outside tmux it also attaches to the project's dedicated session.
  Finish any sidebar edits first. Agent processes keep running.
