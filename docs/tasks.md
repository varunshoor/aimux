# Tasks and swarms

Highlight an interactive agent. Press **t** for one worker or **s** for a
swarm. Write a self-contained task. Workers receive your instruction and
the checkout, with no chat history. **Enter** launches and **Alt+Enter**
inserts a newline. Each worker can spend provider credits.

Workers show the tool activity their CLI reports. The elapsed timer
appears after 15 seconds without an update. It measures time since launch
and does not estimate completion. Tool output stays out of the activity
list. See [Authentication and billing](configuration.md#authentication-and-billing)
for the API key setting.

The sidebar shows an unread dot for a new result. After you read it,
a successful worker shows a green check by default. An idle interactive
agent keeps its circle.

## Decide what happens when the work finishes

Select **Delivery** and press **←** or **→** to cycle through the choices.
Press **↑** from the first line of a draft or from **Mode** in Swarm to
reach Delivery. **Enter** returns to the editor. **Ctrl+D** also cycles
forward while you type.

New tasks and retries start in manual mode. If you launched the work from
`claude-1`, both automatic choices submit the worker results to that same
Claude process.

| Choice | What you can expect |
| --- | --- |
| Manual | Nothing is sent automatically. Select the finished worker or swarm in the sidebar and press **b** to choose which agent gets the results. |
| Summarize & Wait for Approval | AIMux asks `claude-1` to summarize the findings, suggest next steps and wait for your approval before editing. |
| Summarize & Continue | AIMux asks `claude-1` to verify and summarize the findings, then continue the original task with its current permissions. |

Both automatic choices start another model turn. A swarm sends one combined
message after every original worker succeeds. A failed or missing worker
blocks the automatic send. AIMux never merges a worker's edits automatically.

AIMux waits for two checks of the original agent's idle, empty prompt.
A draft, approval dialog, copy mode or busy agent can delay submission.
Checks continue while parked. Press **Ctrl+D** on the result or comparison
screen to cancel a pending send. If a paste was interrupted, check the
recipient before sending again. Delivery confirms submission to the
terminal. The provider may still reject the message.

## One worker

A task starts in a new Git worktree by default. **Ctrl+W** selects the
shared checkout, where edits affect your files directly. With
[`worktrees.enabled = false`](configuration.md), new tasks always use the
shared checkout and new swarms are unavailable.

Press **t** on the worker to see activity or output. **Tab** opens history.
Use **r** for a follow-up or **Shift+R** to edit the previous instruction.
A retry reuses the checkout and replaces the saved result. Include any
context the worker will need for that turn.

## Several workers

Choose **Compete** for independent solutions or **Review** for findings
with file references. Review asks workers to avoid edits. Their checkouts
are still writable. Each worker gets a separate worktree.

Use **←/→** to change mode. **Space** toggles a worker, **→** opens model
settings, **+** duplicates a provider and **−** removes a duplicate.
**Tab** switches between workers and the task. The last setup is saved.

Press **s** on a member to compare outputs. **d** shows a diff and **m**
opens [merge review](worktrees.md). Press **b** on a member for one result
or on the group to send the bundle. To close a review without sending it,
select the swarm, press **x** and confirm with **y**. A text review needs
no merge. The starting agent is the agent selected at launch.

For swarms started through MCP, the original caller can
[retry a failed worker or add another opinion](mcp.md#retry-a-worker-or-add-another-opinion)
without restarting the other workers.

## Send manually

Press **b**, choose a recipient and press **Enter** to review. Add an
optional instruction. **Tab** switches to scrolling, **Esc** goes back
and **Enter** submits. Without instructions the recipient is asked to
summarize and wait for approval.

If AIMux cannot confirm that the recipient's prompt is empty, it stops
before pasting and keeps the review open. An unfamiliar placeholder can
trigger this check even when the agent is idle.

Successful submission closes the included workers. [Worktree cleanup](worktrees.md#clean-up)
removes unchanged swarm checkouts by default. A saved result stays readable
after its checkout is gone. Revising in place requires the original checkout.
AIMux stores the latest manual prompt, settings and up to
1 MiB of response text under `$XDG_DATA_HOME/aimux/tasks`, grouped by project
path and tmux session name. The default base is `~/.local/share`.
Oversized answers fail explicitly to prevent forwarding a partial review.
Use **t** to scroll the saved result if it exceeds your tmux scrollback.
MCP results last only while their panes exist. Keep secrets out of prompts.
