# Worktrees for parallel streams

Several streams of work run at once. Each has its own branch, its own git
worktree and one lead session. `scripts/worktree` is the only tool that
creates, lists or removes them (`just worktree` passes through to it). The
rules sessions follow are in `CLAUDE.md`.

A task can also be done without a worktree, on a branch in the main
checkout, one such task at a time. The same command tidies up after it.

## Layout

```
projects/
  nommie/                  the main checkout
  nommie-worktrees/
    <stream>/              one worktree for each stream, on branch <stream>
```

The main checkout starts streams and cleans up after them. It is on `main`
except while a task is being done in it.

## Starting a stream

From the main checkout:

```
scripts/worktree new <stream>
```

This fetches, creates branch `<stream>` from `origin/main` in a new worktree,
runs the setup below and opens an editor window on the worktree (`code`; if
that command is missing, it prints the folder to open). Start the stream's
session in that window. The session must start in the worktree: the agent
hooks find the project from where the session began. Each stream keeps its
own window, with its own diff to review.

## What setup does

`scripts/worktree setup` makes the checkout it is run in usable. It runs as
part of `new`, and is safe to run again; it never replaces a file that
exists.

| Step | Why |
|---|---|
| Copy `.env` from the main checkout, or from `.env.example` | Untracked files do not come with a new worktree |
| Copy the local agent settings (`settings.local.json`) from the main checkout, if it has them | The same |
| Write `.env.worktree` | Identifies the worktree; see below |
| Install the front end's dependencies | The format hook and the front-end checks need them |
| Download the Go modules | So the first build does not wait for them |
| Report tools that are missing or not at their pinned version | The other scripts refuse to run with a wrong version |

Nothing else needs doing: generated code is committed, the Go build cache
and the pnpm store are shared by every checkout on the machine, the editor
and agent configuration is tracked, and the repository has no git hooks.

## The worktree's environment file

`.env.worktree` holds two values that stay the same for the worktree's life:

- `WORKTREE_SLUG`: the worktree's folder name in lower case, with every
  character but letters and digits made an underscore, starting with a
  letter, at most 20 characters, and unique among the worktrees. It is safe
  inside a database name.
- `WORKTREE_PORT_OFFSET`: a multiple of 100 that no other worktree holds.

The main checkout has no such file: it is the plain checkout, with offset 0.

Nothing reads these values yet. Until something does, every checkout shares
the development database and the ports in `.env`, so only one can run the
server or `just db-reset` at a time. Integration tests are safe to run in
several worktrees at once: `scripts/test` makes them take turns.

## Seeing where streams stand

```
scripts/worktree list
```

For each worktree: its branch, its pull request and how that stands (open,
behind `main`, conflicting, merged, closed), uncommitted and untracked
files, and commits GitHub does not hold.

## When `main` moves under an open pull request

A pull request merges only when its branch is up to date with `main`, so
that the checks have run on the combination. When another stream merges
first, merge `origin/main` into the branch in its worktree and push. Do not
rebase and do not update the branch on GitHub: both leave the local branch
different from the pull request's head, and cleanup would then refuse it.

A conflict in generated code is settled by running `scripts/generate`, never
by hand.

## Tidying up after merges

From the main checkout:

```
scripts/worktree clean --dry-run
scripts/worktree clean
```

Pull requests merge by squash, so git cannot tell that a branch was merged;
the pull request on GitHub is the evidence, and `clean` is the only thing
that deletes a branch.

If the main checkout is on a task's branch, `clean` deals with that first.
The branch must pass the first two checks below. The checkout then switches
to `main`, `main` is fast-forwarded, and the branch is deleted, on GitHub
too if it is still there at the same commit. If the branch fails the checks,
`clean` reports why and stops without examining any worktree.

`clean` then updates `main` and examines every worktree. A worktree is
removed, with its branch, only if:

- a pull request for its branch is merged into `main`, its merge commit is
  on `origin/main`, and the branch's tip is the commit that was that pull
  request's head when it merged;
- it has no uncommitted changes and no untracked files;
- its ignored files are only those setup or a build recreates:
  `.env.worktree`, the installed dependencies, the front end's build
  output, and a `.env` or local agent settings that still match their
  source.

Anything else is left alone and reported with the reason. So is a worktree
that is locked, has no branch checked out, or holds the folder the command
was run from. Exit code 3 means
GitHub or the remote could not be consulted, or gave an unclear answer;
nothing is removed.
