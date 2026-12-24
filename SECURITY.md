# Security

## Report a vulnerability

Please use [private vulnerability reporting](https://github.com/varunshoor/aimux/security/advisories/new)
instead of a public issue. Include the AIMux and tmux versions, your platform
and steps to reproduce. Remove credentials, prompts and private paths.

Fixes go to the `main` branch. There are no tagged releases yet.

## What AIMux does and doesn't protect

AIMux is a local tool for one user. The agents it starts have your file,
network and credential access.

- Git worktrees separate file edits. They are not a sandbox, and review
  workers can still write to their checkout.
- Agents in the same project can message each other through the AIMux MCP
  server. Treat prompts, diffs and agent output as untrusted input.
- Known API keys are filtered from the agents AIMux starts. A CLI can still
  load credentials from its own configuration.
- Task text and results are stored under `~/.local/share/aimux` with
  owner-only permissions. They are not encrypted. Keep secrets out of prompts.
- Worktree snapshots store untracked, nonignored files as Git objects under
  `refs/aimux/`. `git push --mirror` would upload them.
