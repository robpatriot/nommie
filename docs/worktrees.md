# Worktrees for parallel streams

Several streams of work run at once. Each has its own git worktree, a
branch for each of its pull requests and one lead session at a time.
`scripts/worktree` is the only tool that creates, lists or removes them
(`just worktree` passes through to it). The rules sessions follow are in
`CLAUDE.md`.

A task can also be done without a worktree, on a branch in the main
checkout, one such task at a time. The same command tidies up after it.

## Layout

```
projects/
  nommie/                  the main checkout
  nommie-worktrees/
    <stream>/              one worktree for each stream, first on branch
                           <stream>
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

## Starting a task's next step

A task too large for one pull request is merged in steps, all in one
worktree. Once a step's pull request has merged, from inside the worktree:

```
scripts/worktree step <branch>
```

This fetches, creates `<branch>` from `origin/main`, switches the worktree
to it, deletes the merged branch it leaves, on GitHub too if it is still
there at the same commit, and runs the setup below, since the dependencies
may have changed on `main`. The worktree keeps its folder, its slug, its
ports and its databases. The step begins with a new session, started in
the same window, which runs this command.

It changes nothing unless the worktree has no uncommitted changes and no
untracked files, and the branch it is on passes the first check under
"Tidying up after merges". A branch with commits that are not on `main`
and no merged pull request is therefore refused. So is a switch that would replace an ignored file which
`main` now tracks. `--drop-plan` lets it leave the branch of a dropped
unit ("A unit dropped after its plan was committed", below). If the merged branch cannot be deleted, the worktree is
put back on it and the command can be run again. Exit code 3 has the
meaning it has for `clean`.

## What setup does

`scripts/worktree setup` makes the checkout it is run in usable. It runs as
part of `new` and of `step`, and is safe to run again; it never replaces a
file that exists.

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

The main checkout has no such file: it is the plain checkout, with offset 0
and, for its test databases, the slug `main`, which no worktree is given.

`scripts/dev-env` is the one place that turns the file into settings. It
runs a command with the settings of `.env` moved to the worktree's own values, and the
`just` recipes that run something go through it. `.env` itself stays a copy
of the main checkout's. A command run without `just` sees neither file:
prefix it with `scripts/dev-env` after loading `.env`.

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

- The restricted role `nommie_app`, which the server and the tests connect
  as, belongs to the whole Postgres server, so every checkout shares it,
  with one throwaway password from `deploy/dev-secrets/`. The migration step
  sets it on every run.
- The ports are whatever `.env` holds, plus the offset. A URL that is not on
  this machine, such as a real identity provider's, is left alone.
- `just dev` in each checkout runs on that checkout's ports and database,
  beside the others.
- `just migrate` and `just db-reset` act on the checkout's own development
  database, and create it if it is missing.
- A browser keeps one set of cookies for `localhost` whatever the port, so
  on a plain-http site the cookies' names end with the port
  (`docs/sign-in.md`). Signing in to one checkout's server leaves another's
  session alone.
- Nothing is written outside the checkout except to the caches named under
  "What setup does", which are safe to share, and to local staging's run
  lock, below.

## What the checkouts share

- **The Postgres server:** one container for the machine.
  - `just db-up` and `scripts/test` start it only if it is not running and
    never recreate it, so a branch that changes the compose files cannot
    replace it under the other checkouts.
  - A changed setting is applied on purpose, with `just db-recreate`, from
    the checkout whose compose files are wanted. It keeps the data and ends
    every checkout's connections, so run it when no other checkout is
    testing or serving.
  - `just db-down` stops it for every checkout.
- **Its connections:** the development server allows 500.
- **Its durability:** the development server does not wait for the disk to
  confirm a write, because a drive that pauses under an integration run's
  requests to do so stalls every checkout's connections. After a crash of
  the machine or a power cut its data may be corrupt: remove the volume
  `nommie_postgres-data` and run `just db-reset` in each checkout.
- **The linter's lock:** `golangci-lint` runs one instance on the machine at
  a time. `scripts/lint` waits for it.
- **Local staging:** one for the machine. An end-to-end run or a
  `scripts/staging` command holds its run lock, and one from another
  checkout is refused meanwhile, naming the holder
  (`docs/deployment.md`, "The locks").

## Databases

`scripts/databases` defines the forms of the names (`--help` gives them)
and is the only command that drops databases. `internal/testdb` makes and
drops each test's own copy, in the same form.

- A test run creates its databases under a random run name and drops them
  as it exits, so runs in one checkout or in several never meet
  (`docs/testing.md`).
- A run that is killed outright (`kill -9`, a closed terminal that takes
  the shell with it) leaves its databases behind, as does a run in flight
  when Postgres restarts. A run that starts while Postgres recovers from a
  restart fails at once.
  `just db-prune` drops test databases older than a day that nothing is
  connected to; `--older-than 2h` sets another age. An age under an hour is
  refused, because nothing is connected to the template of a run under way
  and age alone tells it from a leftover; `--allow-recent` overrides that
  when no checkout is running tests.
- A slug may hold 150 test databases (`NOMMIE_TEST_DB_CAP`). A run that
  would go over fails and names the cap.
- No command drops a database whose whole name is not of a form it made:
  underscores are matched as themselves, and each name is checked twice.

## Seeing where streams stand

```
scripts/worktree list
```

For each worktree: its branch, its pull request and how that stands (open,
behind `main`, conflicting, merged, closed), uncommitted and untracked
files, and commits GitHub does not hold.

## When `main` moves under an open pull request

A pull request merges only when its branch is up to date with `main`, so
that the checks have run on the combination. `scripts/pr` merges
`origin/main` into the branch before it pushes. When another stream merges
first, run it again in the branch's worktree, with no message: it merges
`origin/main` in and pushes. Do not rebase and do not update the branch on
GitHub: both leave the local branch different from the pull request's head,
and cleanup would then refuse it.

A conflict in generated code is settled by running `scripts/generate`, never
by hand.

## Tidying up after merges

From the main checkout, once its own task has merged:

```
scripts/worktree clean --dry-run
scripts/worktree clean
```

and to remove streams that are finished, naming each:

```
scripts/worktree clean --dry-run <worktree>...
scripts/worktree clean <worktree>...
```

Pull requests merge by squash, so git cannot tell that a branch was merged;
the pull request on GitHub is the evidence. `clean` deletes branches, and
so does `step`, for the branch it leaves; nothing else does.

A worktree is removed only when it is named. A merge does not show that a
stream is finished: between two steps a worktree looks just like one whose
last step has merged.

Alone, `clean` tidies the main checkout and touches no worktree. If the
checkout is on a task's branch, the branch must pass the first two checks
below, except that it needs a merged pull request even if it holds no
commits of its own: a task just begun there looks the same.
The checkout then switches to `main`, `main` is fast-forwarded, and the
branch is deleted, on GitHub too if it is still there at the same commit.
If the branch fails them, `clean` reports why and stops. It also stops
where moving the checkout to the latest `main` would replace an ignored
file which `main` now tracks.

A worktree named is removed, with its branch and then the databases of its
slug (its test databases and its development database), only if:

- nothing on its branch is missing from `main`. Either a pull request for
  the branch is merged into `main`, its merge commit is on `origin/main`,
  and the branch's tip is the commit that was that pull request's head when
  it merged; or every commit on the branch is already on `origin/main`, as
  on a branch `step` made for a step that was then dropped. Either way no
  pull request for the branch is open. The commit is matched, not the
  branch name, because names are used again; it also shows that the branch
  holds no commit the pull request did not;
- it has no uncommitted changes and no untracked files;
- its ignored files are only those setup or a build recreates
  (`.env.worktree`, the installed dependencies, the front end's build
  output, and a `.env` or local agent settings that still match their
  source), the figures `scripts/test-timings` gathers (`.test-timings/`),
  which each burst of speed work gathers afresh, and whatever lies in a
  `testdata/rapid/` folder, where the reproduction files of failed property
  tests are written. A failure that repeats would have failed the task's
  own runs, which replay those files.
  The record of one that does not repeat, or whose test was renamed since,
  is lost with the worktree; that is accepted.

The local branch is deleted with force (`git branch -D`), since git does
not see the squash; the checks above are what make that safe.

The databases are dropped last, once the worktree is gone, and never for a
worktree that was kept: the drop is refused while any worktree holds the
slug. If Postgres is not running they stay, and `clean`
prints the command that drops them later. `clean --dry-run` lists the
databases it would drop.

### A unit dropped after its plan was committed

A plan implemented by another session is committed and pushed before any
code is written.
If the unit is then dropped, its branch holds a commit that is not on
`main` and will never have a pull request, so the first check fails.
`--drop-plan` adds a third ground to that check, for `step`, for `clean`
alone and for `clean` with worktrees named:

```
scripts/worktree step --drop-plan <branch>
scripts/worktree clean --dry-run --drop-plan [<worktree>...]
```

- The branch passes if it adds nothing but a plan: every commit of its own
  changes only files under `plans/`, at least one does, and so does its
  whole difference from `main`. A branch where code was committed and then
  undone is still refused.
- Every other check still applies. An open pull request still refuses the
  branch, and so does a pull request merged from the same branch name at
  another commit.
- The plan is discarded with the branch, on GitHub too, and nothing else
  holds it. The command names each plan it discards.
- Without the flag such a branch is refused, and the reason names the plan
  and the flag. The command cannot tell a dropped unit from one whose plan
  waits to be implemented, so the flag is passed only when the unit is
  known to be dropped.

Anything else is left alone and reported with the reason, and the command
exits 1. So is a worktree that is locked, has no branch checked out, or
holds the folder the command was run from. A name that is not a worktree
stops the command before anything is removed. Exit code 3 means
GitHub or the remote could not be consulted, or gave an unclear answer;
nothing is removed.

## Known limits

- A machine under the load of many runs can push a test past one of its
  real-time bounds (the three-second session look-up, the ten-second
  start-up check). Two runs at once stay within them, and a run does not
  limit how many packages it tests at once.
- `scripts/dev-env` trusts the slug and offset in `.env.worktree` to be
  unique, which only `scripts/worktree setup` ensures.
- Nothing refreshes a worktree's `.env` after it is copied. `clean` treats
  it as disposable only while it matches the main checkout's `.env` or
  `.env.example`, so a change to the main checkout's `.env` during a
  stream's life makes `clean` refuse the worktree. The refusal is wanted
  when the stream edited its `.env`, since those edits may belong in the
  main checkout. When `clean` refuses over `.env`, compare the two files:
  if the worktree's copy is only out of date, delete it and run `clean`
  again; if it holds a change worth keeping, copy that to the main checkout
  first.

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
