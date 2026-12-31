# 68. A build records which versions its schema serves, and a deploy refuses the rest

Status: accepted, on 2026-12-23; amended on 2026-12-31

## Context
A removal from the schema waits one release, so a deploy of the next
version, or a rollback to the one before, is safe. A deploy that skips a
version, or a rollback further back, can leave a backend reading what a
later version removed. `scripts/check-removals` finds that, but needs a
checkout, the versions' tags and `sqlc`; the host that deploys has Docker
alone. The poller deploys the highest version it finds, so an environment
that lags behind skips versions by itself. A rollback is a high version
tagged on an old commit, so the order of versions is not the order of
schemas.

## Decision
- Every build finds which earlier versions its schema serves and carries
  the answer: its commit's time and a boundary, the commit time from which
  on a backend is served. `scripts/schema-record` walks the version tags by
  commit time, newest first, compiles each one's queries against the
  build's migrations, and stops at the first that fails, at one whose first
  migration differs, or after the 10th full version. The images of the
  backend and the deployer carry it as labels, and the migration binary
  holds it.
- The build lists origin's tags itself and fails without them. The boundary
  is safe only when every version between it and the build was compared, and
  a checkout's tags go stale. `--tags-as-held` is for an emergency with
  origin unreachable: the images say so, and a deploy of them warns.
- The database holds one such record, of the newest build by commit time
  whose migration ran on it. The migration step writes it, after the
  migrations, and never lowers it.
- Before the migration, a deploy takes the newer of the target's record and
  the database's, the schema the deploy leaves, and is refused unless that
  serves both the backend running, which meets it during the deploy, and
  the target, which after a rollback is older than it. One package,
  `internal/deployer/schema`, holds the rule for the deploy and the poller.
- The poller, when the highest version is refused, deploys the newest it
  can reach, and goes on from there. A person, who named a version, is
  refused outright. Nothing overrides a refusal, and local staging applies
  the same rule.

## Alternatives rejected
- **Recording the columns each version reads, checked against the live
  database.** A second and harder way to decide what a query needs, beside
  the compile that already defines the rule.
- **Compiling the running version's queries in the deployer.** Its image
  would need `sqlc` and both versions' files.
- **Deploying every version in turn.** Slow, and most steps are not needed.
- **The database's record as a Swarm config,** beside the poller's. It
  outlives a removed volume and drifts from the data it describes.
- **Making the record when a version is published.** Images are built for
  each commit before a version is tagged on it, and those built by hand in
  an emergency would have none.
- **No limit to the walk, or a window of time.** A build's time would grow
  with history, or vary with how often versions are released.
- **Falling back to the checkout's tags with a warning.** It fails open,
  and nobody reads a build's log.
- **The poller refusing and waiting.** Nothing alerts on a stalled
  environment, and the poller holds what it needs to take the safe step.
- **A flag that lets a refused deploy through.** A refusal means that
  queries do not compile against the schema they would meet.

## Consequences
- A build asks origin for its tags and, once the first migration is frozen,
  compiles up to ten versions and the candidates between them.
- The limit is conservative: a deploy over a wider gap is refused although
  it might be safe, and goes by a version between.
- The check sees what `sqlc` sees, and rests on review for the rest
  (record 58).
- A deploy by commit is judged by its commit's time. For a commit between
  two versions that is wrong only when a column was added and removed again
  between them, which the removal rule makes unlikely.
- Builds of one commit time cannot be told apart, so a deploy of one over
  another is allowed even when the second's schema does not serve the first.
  It takes two commits of `main` in one second, or a build of uncommitted
  work, which is never published.
- Until go-live, a version that edits the first migration serves none
  before it, so its deploy is refused until the environment starts again
  with a new database.
- After a take-down Postgres has to be started before the check. The deploy
  starts the stack with no backend, and a refusal takes it down again.
