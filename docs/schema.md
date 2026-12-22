# Changing the schema

The rules for a migration that the versions around it can live with. How
to edit the schema is in `docs/architecture.md`, "Where a change goes".

## A removal waits one release

During a deploy the old backend and the new one share one database, and the
migration runs before either is replaced. So a migration removes a table or
a column only once the version already deployed has stopped using it: a
removal waits one release. A version that removes from the schema is
tagged only once the version before it runs everywhere it will be
deployed, since a deploy that skips the one between runs its old backend
against a schema without what it reads. A rollback further than the
version before meets the same trap (`docs/public-environments.md`, "Rolling back").

## The check

`scripts/check-removals`, run by `scripts/lint`, compiles the queries of the
highest full version among the checkout's tags against the working tree's
migrations with `sqlc`, and fails when one no longer compiles. Given a
version, `scripts/check-removals <version>` compares with that one instead.
It skips, passing, when the checkout has no full version, and while the
first migration differs from the version's: that database is recreated
(`docs/deployment.md`, "A new database before go-live"), so the rule
protects nothing. A local run compares with the tags the checkout has:
`git fetch --tags` brings them up to date, or `scripts/fetch-release-tag`
fetches the highest full version's alone. CI runs the latter.

The word `CASCADE` is refused in a migration, except in `ON DELETE CASCADE`
and `ON UPDATE CASCADE` written on one line: it drops what depends on the
object without naming it, where the check cannot see it. Text after `--` is
not read.

## What review must catch

The check cannot see:

- a column whose type changes;
- a `NOT NULL` column added with no default, which the old backend's inserts
  leave out. Postgres refuses it on a table with rows, so the migration
  fails with the old version still serving; on an empty table it gets
  through;
- an enum that loses a value or is replaced;
- a column that keeps its name and changes its meaning.
