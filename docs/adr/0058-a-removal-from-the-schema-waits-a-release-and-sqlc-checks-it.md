# 58. A removal from the schema waits a release, and sqlc checks it

Status: accepted, on 2026-12-18; amended on 2026-12-21

## Context
During a deploy the old backend and the new one share one database, and the
migration runs before either is replaced. A table or a column the old
backend still reads, removed by that migration, breaks it for the length of
the deploy, and breaks a rollback after it. Several merges may wait between
two releases, so `main` is not what is deployed: what runs is the highest
full version. CI's lint job checks out two commits and no tags. The schema
and the queries are separate folders, read by `sqlc`, which the project
already pins in `go.mod`.

## Decision
A migration may remove a table or a column only when the version already
deployed had stopped using it: removing waits one release.
`scripts/check-removals`, run by `scripts/lint`, checks it.

- The check compiles the queries of the base with `sqlc compile`, against
  every migration of the working tree, with a configuration made for the
  run in a temporary folder. `sqlc compile` checks nothing unless the
  configuration has a `gen` section, so it has one, with `sqlc.yaml`'s
  options; it writes no file.
- The base is the highest full version among the tags the checkout has,
  ordered by `deploy/scripts/highest-version releases`. Candidates are passed
  over: production accepts full versions alone. A named commit replaces it.
- The check uses no network. CI runs `scripts/fetch-release-tag` first,
  which lists the origin's tags and fetches the highest full version's
  alone, at depth 1 when the checkout is shallow and lacks its commit: a
  fetch at depth 1 makes its commit the edge of the history held, which
  would make a full clone shallow, or cut off the parent CI's lint compares
  the API with. In CI no full version on
  the origin is a failure; a repository with none passes the check.
- The word `CASCADE` is refused in a migration, line by line, except in
  `ON DELETE CASCADE` and `ON UPDATE CASCADE` written on one line. Without
  it Postgres refuses to drop what something depends on, so every removal is
  written out where `sqlc` sees it. What follows `--` is not read.
- While the first migration is edited in place before go-live, a deployed
  database is recreated for any change to it, so the check passes without
  compiling when the first migration differs from the base's.

## Alternatives rejected
- A real Postgres with the schema applied and each query prepared: it sees
  more, but needs a database in the lint job and code to extract and prepare
  the queries.
- Generating code from the base's queries against the old schema and the
  new, and failing when it differs: it catches a changed type and not a
  `NOT NULL` column, and fails on a harmless added column wherever a query
  selects a whole row.
- Comparing with `main`: releases lag behind it.
- Fetching every version's tag at depth 1: simpler, but the fetch grows with
  every release and candidate.
- Refusing `CASCADE` only after `DROP` or `ALTER`: it needs statements
  parsed to be sure, and a word refused line by line cannot be slipped past
  by spreading a statement over lines.
- Guarding a deploy that skips a version, by the deployer compiling the
  running version's queries before it migrates, or by the poller deploying
  each version in turn: much larger, and to weigh again when production
  becomes a second environment that may lag behind public staging.

## Consequences
- A removal is two releases: one stops using it, the next removes it.
- Three changes pass the check and rest on review: a column whose type
  changes, a `NOT NULL` column added with no default (Postgres refuses one
  on a table with rows, so the migration usually fails with the old version
  still serving), and an enum that loses a value or is replaced. So does a
  column that keeps its name and changes its meaning.
- A deploy that skips a version is not guarded. A version that removes
  something is tagged only once the version before it runs everywhere it
  will be deployed, and `scripts/check-removals <the version running>`, in a
  checkout of the version to deploy, checks any jump.
- Until go-live only the check's own tests exercise it. Nothing yet refuses
  an edit to the first migration after go-live.
- A local run compares with the tags the checkout has, which may be stale;
  CI is the authority.
