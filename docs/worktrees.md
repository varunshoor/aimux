# Fork, hand off and integrate

For a fresh conversation in a separate checkout, press **n** then **Space**
to check **New Git worktree**. You can toggle it on the provider, model or
effort page. AIMux creates the worktree from the project directory when you
confirm the launch. It copies local changes without passing along conversation
history. Cancelling leaves Git untouched. Each new picker starts with the
toggle off.

The sidebar shows a branch icon before the names of agents using an
AIMux worktree. It appears as **⎇** in Unicode mode, **W** in ASCII mode
and a Git branch in Nerd Font mode. Press **?** to see the branch name.

**Fork** with **f** to try a change independently. **Hand off** with **h**
to continue in the same directory using another provider. Both keep the
original agent open. Avoid simultaneous edits in a shared checkout.

## Choose what to share

**Enter** accepts the highlighted provider. **→** changes model and effort.
Claude, Codex and Grok can fork their own conversations natively when AIMux knows
the exact session ID. Other transfers show a review first.

AIMux reads saved user and assistant turns from Claude JSONL, Codex rollouts,
OpenCode `opencode.db`, agy `transcript.jsonl` or `grok export`, falling back to
a visible submitted prompt. Long transcripts are automatically compacted into a
structured checkpoint preserving the original request and latest turns (press
**Ctrl+K** during handoff review to toggle between compacted and raw recent
turns). Handoffs also include tracked `git status` and `git diff --stat`
context. Review the text for secrets. A prompt may appear in local process
arguments, tmux metadata and provider history. If no text is available,
**Enter** still starts the agent.

For a handoff, type an optional task. **Alt+Enter** adds a line, **Tab**
switches to scrolling, **Ctrl+T** toggles context, **Ctrl+K** toggles
compacted vs raw transcript and **Enter** sends.
With context alone, the receiving agent is asked to summarize and wait.

## Know what gets copied

Each new worktree gets an `aimux/` branch and a name based on the model,
effort and first available number, such as `opus-max-1`. Forks use a new
worktree by default. **Space** in the fork menu switches to the shared
checkout. Outside Git the shared folder is the only option.

The copy starts at HEAD and includes staged, unstaged and nonignored
untracked files. Ignored files such as `.env` and
`node_modules` stay behind, and submodules are not set up. Symlinks may still point to
shared files. Pause edits during the copy. A Git worktree shares refs,
objects and machine permissions with the original repository.

## Bring files back

1. Select a fork or worker and press **m**. Review compares its current
   files with the starting snapshot, including committed and uncommitted
   changes. Inherited edits left untouched are excluded.
2. **d** shows a diff. **Space** toggles a file and **a** toggles all.
3. **Enter** previews applying the selection as unstaged changes.
   **s** previews a squash commit and needs a clean parent. Check the
   destination and press **y** to confirm. **Esc** cancels.
4. Use **r** to refresh a stale review. After a partial application the
   remaining changes are still available. The original commit history
   and staging choices stay in the fork.

## Clean up

Press **w** to see the repository's worktrees, size, age and the latest
sidebar cleanup counts. A filled dot means a pane uses the checkout.
**Ctrl+C** parks agents and keeps their checkouts in use.

Git supplies the list of linked worktrees. The main checkout is excluded.
Press **r** to refresh after moving or removing a worktree in Git.
**Git only** marks a checkout without a matching AIMux record. Manage it
with Git. Recovery copies appear separately in the archive count.

AIMux records the starting files, staging state and owning pane so it can
identify worker edits and protect shared checkouts. Local Git refs under
`refs/aimux/` keep the starting snapshots available. Removing a worktree
directly with Git can leave these refs and records behind. They can preserve
uncommitted changes and reserve the old worktree name. Snapshots include
untracked files that are not ignored, so avoid `git push --mirror` from a
repository that uses AIMux.

Press **x** to close an interactive agent created with **n** or **f**.
If its own worktree is unchanged since launch, AIMux removes the worktree
and branch without prompting. Edits inherited from the parent count as
unchanged.

If there are new edits, untracked files, staged changes or commits, the
sidebar shows the branch name and keeps the agent open until you choose.

| Key | Result |
| --- | --- |
| **y** | Close the agent and archive the worktree. Use **w**, then **u** to restore the branch, working files and index. |
| **n** | Close the agent and keep the worktree and branch. |
| **Esc** or **Enter** | Cancel and leave the agent running. |

AIMux checks again after closing the agent. If another edit arrived or
another pane is using the worktree, AIMux keeps it in place. Inspect it
with **w**. An archive you chose with **y** stays in recovery until you
restore or manually purge it. Exiting the CLI directly keeps an unchanged
interactive worktree.

When you dismiss workers, send their results or close the project, AIMux
checks the affected worktrees. Opening the sidebar checks the repository
again, including after an interrupted session.

- An unchanged review or compete worker loses its checkout and branch
  immediately. AIMux checks its recorded swarm identity and compares HEAD,
  the index and working files with the launch snapshot. Inherited files
  count as unchanged.
- Pressing **x** on a single MCP worker also removes its unchanged checkout
  and branch. A finished older review qualifies when its saved task matches
  the selected worker. Closing the parent alone does not count as dismissing
  a single job. Ordinary manual tasks retain their checkout for revisions.
- A fully integrated checkout moves to recovery once unused. Press **u**
  in the manager to restore the branch, working files and index. Restore
  parents first. A restored checkout stays available until another merge.
- Active and parked panes, unmerged changes, pending merge requests,
  ignored files and uncertain ownership prevent automatic removal.
  Check editors and shells outside the current tmux server yourself.
- After seven days, opening the project can purge safe archives whose
  contents still match and whose integrated changes remain in the parent.
  Older archives without verification data and explicit discards require
  manual purge. The manager shows the earliest eligible date.

Set [`worktrees.auto_cleanup = false`](configuration.md) to keep worktrees
without prompting on agent close and manage them manually. **c** offers
to archive safe, inactive checkouts. **x** in the
manager asks before archiving one checkout, even with unmerged changes.
On an expired archive, **x** followed by **y** permanently removes it.

### Older review swarms

Older records lack a swarm ID. If the worker pane is already gone, the
sidebar cannot match it to a close event. Run `aimux cleanup ID...` from a tmux shell
in the project's repository, using the exact IDs from **w**. For example,
`aimux cleanup opus-high-1 codex-1` checks each named checkout independently.
It requires a matching finished legacy review and the original snapshot.
Live, changed and unknown checkouts are skipped. Saved task text remains
available under **t**.

Worktrees and records live under `$XDG_DATA_HOME/aimux`, normally
`~/.local/share/aimux`. Keep Git's `refs/aimux/` recovery references intact.
