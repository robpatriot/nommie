# Parallel streams: what is not yet proven

Streams are paused; work is done in the main checkout. `docs/worktrees.md`
describes the workflow, `CLAUDE.md` holds the rules, and `scripts/worktree`
creates, sets up, lists and removes worktrees. Read this before streams
resume.

## To settle before resuming

- **A worktree's `.env` goes stale, and then keeps the worktree.** Setup
  copies the main checkout's `.env` only when the worktree has none, and
  `step` keeps the one it finds, so a later change to `.env.example`
  reaches the main checkout's copy by hand and no worktree's. `clean`
  counts `.env` as disposable only while it matches the main checkout's
  or `.env.example`; it kept `user-lobby-streams` for that reason. The
  check is right to refuse, since it cannot tell a stale copy from local
  edits. Nothing yet refreshes a worktree's `.env`; weigh that.
- **Staying inside a worktree is a rule, not a guard.** Git refuses to check
  out `main` twice; nothing stops a session editing another worktree's
  files by path. Add a `PreToolUse` hook if it is seen broken.

## Not yet proven

Each was exercised by hand on a throwaway repository with a stand-in for
`gh`, unless said otherwise.

- `scripts/worktree step`: not yet run in a live worktree or against GitHub.
- `clean` removing a merged worktree that holds `testdata/rapid/` files.
- `clean --dry-run` listing the databases of a worktree whose pull request
  has merged.
- Against GitHub: deleting a branch GitHub left behind (the one real
  removal so far found it already deleted), and the conflict flow. Rehearse
  the conflict flow once: open a throwaway pull request from a stream cut
  before another merged and changing the same line; confirm
  `scripts/worktree list` shows the conflict, merge `origin/main` in, then
  close it unmerged and confirm `clean` refuses it.
- Setup's copy of local agent settings: the main checkout had none when
  the first worktree was made.

## Known limits

- A run killed outright (`kill -9`, a closed terminal that takes the shell
  with it) leaves databases until `just db-prune`.
- A run that starts while Postgres recovers from a restart fails at once,
  and a run in flight when it restarts leaves its databases for `prune`.
  Both are accepted.
- A machine under the load of many runs could push a test past one of its
  real-time bounds (the three-second session look-up, the ten-second
  start-up check), though two runs at once did not. Limiting how many
  packages a run tests at once was considered and not done: two overlapping
  runs peaked at a load of 12 on 16 cores.
- One integration run peaks at about 60 connections and 45 databases on 16
  cores. Both grow with the number of cores, since tests run in parallel.
- `scripts/dev-env` trusts the slug and offset in `.env.worktree` to be
  unique, which only `scripts/worktree setup` ensures.

## Claude Code and worktrees

- **Claude Code's own worktree support is not used.** Checked on 2026-12-07
  against the documentation: it places worktrees under `.claude/worktrees/`
  and no setting moves them; only a `WorktreeCreate` hook can, and that
  changes every native worktree feature. `CLAUDE_PROJECT_DIR` stays at the
  folder a session started in even after it enters a worktree, and the
  format hook and the test engineer's edit guard depend on it: so a stream's
  session is started in its worktree, never switched into it.
- **Auto memory is shared** with a worktree beside the repository's folder:
  the first stream's session loaded the main checkout's memory index. A
  session started in a worktree also loaded that worktree's `CLAUDE.md` and
  rules.
