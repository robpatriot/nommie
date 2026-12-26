# Worktrees for parallel streams

Several streams of work run at once. Each has its own git worktree, a
branch for each of its pull requests and one lead session at a time. A task
can also be done without a worktree, on a branch in the main checkout, one
such task at a time. `scripts/worktree` starts, lists and tidies up both;
its `--help` describes each command. The rules sessions follow are in
`CLAUDE.md`.

## Layout

```
projects/
  nommie/                  the main checkout
  nommie-worktrees/
    <stream>/              one worktree for each stream, first on branch
                           <stream>
```

The main checkout is on `main` except while a task is being done in it.

## Starting a stream, and its next step

`scripts/worktree new <stream>`, from the main checkout, makes the worktree,
sets it up and opens an editor window on it. Start the stream's session in
that window: the agent hooks find the project from where the session began.

`scripts/worktree step <branch>`, from inside the worktree, starts the next
step once the last one's pull request has merged. The worktree keeps its
folder, ports and databases. It changes nothing unless the worktree has no
uncommitted changes and no untracked files, and the branch it leaves passes
the first check under "Tidying up after merges". If the merged branch cannot
be deleted, the worktree is put back on it and the command can be run again.

Both run `scripts/worktree setup`, which copies `.env` and the local agent
settings, writes `.env.worktree` and installs the dependencies. It never
replaces a file that exists.

## What a checkout has to itself

Every checkout can run the server, the fake identity provider, the
front-end dev server and the tests at the same time as the others.

| | Main checkout | Worktree |
|---|---|---|
| Server (`LISTEN_ADDR`) | port 8080 | 8080 plus the offset |
| Fake identity provider (`OIDC_ISSUER_URL`) | port 8081 | 8081 plus the offset |
| Front-end dev server (`PUBLIC_URL`) | port 5173 | 5173 plus the offset |
| Development database | `nommie` | `nommie_dev_<slug>` |
| Test databases | `nommie_test_main_<run>_<role>` | `nommie_test_<slug>_<run>_<role>` |

- `.env.worktree` holds the worktree's slug and its port offset, a multiple
  of 100. Both are unique among the worktrees and never change. The main
  checkout has no such file.
- `scripts/dev-env` runs a command with the settings of `.env` moved to the
  worktree's own values, and the `just` recipes go through it. `.env` itself
  stays a copy of the main checkout's, so a command run without `just` needs
  `scripts/dev-env` before it.
- A browser keeps one set of cookies for `localhost` whatever the port, so
  on a plain-http site the cookies' names end with the port. Signing in to
  one checkout's server leaves another's session alone.

## What the checkouts share

- **The Postgres server:** one container for the machine, and with it the
  role `nommie_app`. It is never recreated by accident, so a branch that
  changes the compose files cannot replace it under the other checkouts.
  `just db-recreate` applies a changed setting on purpose. It ends every
  checkout's connections, as `just db-down` does, so run either when no
  other checkout is testing or serving.
- **Its durability:** the development server does not wait for the disk to
  confirm a write (`docs/development.md`). After a crash of the machine or a
  power cut its data may be corrupt: remove the volume
  `nommie_postgres-data` and run `just db-reset` in each checkout.
- **The linter's lock:** `golangci-lint` runs one instance on the machine at
  a time. `scripts/lint` waits for it.
- **Local staging:** one for the machine. A command that would disturb
  another checkout's run is refused, naming the holder
  (`docs/deployment.md`, "The locks").

## Test databases left behind

A test run drops its databases as it exits. One that is killed outright
(`kill -9`, a closed terminal that takes the shell with it) leaves them
behind, as does a run in flight when Postgres restarts. `just db-prune`
drops those older than a day that nothing is connected to. A run that would
take its checkout over 150 test databases fails and names the cap.

## When `main` moves under an open pull request

`scripts/pr`, run again in the branch's checkout with no message, merges
`origin/main` in and pushes. Do not rebase and do not update the branch on
GitHub: both leave the local branch different from the pull request's head,
and cleanup would then refuse it.

## Tidying up after merges

From the main checkout, once its own task has merged, or to remove streams
that are finished, naming each:

```
scripts/worktree clean [--dry-run]
scripts/worktree clean [--dry-run] <worktree>...
```

Pull requests merge by squash, so git cannot tell that a branch was merged;
the pull request on GitHub is the evidence. Alone, `clean` returns the main
checkout to an up-to-date `main`, deletes the branch it was on and touches
no worktree.

A worktree is removed only when it is named, since between two steps it
looks just like one whose last step has merged. It is removed, with its
branch and databases, only if:

- **nothing on its branch is missing from `main`.** Either a pull request
  for the branch merged, and the branch's tip is the commit that was its
  head; or every commit on the branch is already on `origin/main`, as when a
  step was dropped before it began. The commit is matched, not the name,
  because names are used again. No pull request for the branch may be open;
- **it has no uncommitted changes and no untracked files;**
- **its ignored files can be recreated or are known to be disposable.** The
  script lists them. Among them are the reproduction files of failed
  property tests, so the record of a failure that did not repeat is lost
  with the worktree.

The main checkout's branch must pass the first two, and needs a merged pull
request even if it holds no commits: a task just begun there looks the same.

Anything else is left alone and reported with the reason, and the command
exits 1. Exit code 3 means that GitHub or the remote could not be consulted,
or gave an unclear answer; nothing is removed.

If Postgres is not running, the databases stay, and `clean` prints the
command that drops them later.

### A unit dropped after its plan was committed

Its branch holds a commit that is not on `main` and will never have a pull
request, so the first check fails. `--drop-plan`, on `step` or `clean`, lets
the branch pass if it adds nothing but files under `plans/`, and discards
the plan with it; nothing else holds the plan. The command cannot tell a
dropped unit from one whose plan waits to be implemented, so the flag is
passed only when the unit is known to be dropped.

## Known limits

- A machine under the load of many runs can push a test past one of its
  real-time bounds (the three-second session look-up, the ten-second
  start-up check). Two runs at once stay within them.
- Nothing refreshes a worktree's `.env` after it is copied, so a change to
  the main checkout's `.env` during a stream's life makes `clean` refuse the
  worktree. Compare the two files: if the worktree's copy is only out of
  date, delete it and run `clean` again; if it holds a change worth keeping,
  copy that to the main checkout first.

## Claude Code and worktrees

- **Claude Code's own worktree support is not used.** It places worktrees
  in a `worktrees` folder under `.claude` and no setting moves them; only a
  `WorktreeCreate` hook can, and that changes every native worktree
  feature. `CLAUDE_PROJECT_DIR` stays at the folder a session started in
  even after it enters a worktree, and the format hook and the test
  engineer's edit guard depend on it: so a stream's session is started in
  its worktree, never switched into it.
- **Auto memory is shared** with a worktree beside the repository's folder,
  and a session started in a worktree loads that worktree's `CLAUDE.md` and
  rules.
