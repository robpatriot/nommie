# Parallel streams: what is not yet proven

`docs/worktrees.md` describes the workflow, `CLAUDE.md` holds the rules, and
`scripts/worktree` creates, sets up, lists and removes worktrees.

## Not yet proven

Each was exercised by hand on a throwaway repository with a stand-in for
`gh`, unless said otherwise.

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

`scripts/worktree` and `scripts/pr` have no automated tests. Both were
checked by hand in a scratch clone with a bare repository as its origin and
a stand-in for `gh` on the path: `scripts/worktree` for its handling of a
dropped unit's plan (`--drop-plan`), and `scripts/pr` for its refusals, a
plan with uncommitted edits, `main` moved with and without a conflict, a
merge concluded after its conflicts were resolved, and a branch whose pull
request had already merged. Once `scripts/pr` asked GitHub over REST, its
GitHub calls were checked again the same way, the stand-in acting as the
desktop (`gh pr merge` works) or the cloud (it fails and the proxy's route
works): the refusal of a squash setting other than the pull request's title
and description, a pull request opened over REST, automatic merging set by
each way and an error showing both when neither works, a re-run that leaves
a set merge alone, and a conflict that cancels it through the proxy's route.
Not yet seen on GitHub itself: whether the proxy's route sets GitHub's own
automatic merge, which the script reads to know a merge is set.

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
- A worktree's `.env` is copied from the main checkout's when the worktree
  is made, and nothing refreshes it. `clean` treats it as disposable only
  while it matches the main checkout's `.env` or `.env.example`, so a change
  to the main checkout's `.env` during a stream's life makes `clean` refuse
  the worktree. Accepted: it is rare, and the refusal is wanted when the
  stream edited its `.env`, since those edits may belong in the main
  checkout. When `clean` refuses over `.env`, compare the two files. If the
  worktree's copy is only out of date, delete it and run `clean` again; if it
  holds a change worth keeping, copy that to the main checkout first.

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
