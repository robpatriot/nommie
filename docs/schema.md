# Changing the schema

The rules for a migration that the versions around it can live with. How
to edit the schema is in `docs/architecture.md`, "Where a change goes".

## A removal waits one release

During a deploy the old backend and the new one share one database, and the
migration runs before either is replaced. So a migration removes a table or
a column only once the version already deployed has stopped using it: a
removal waits one release. A deploy that skips the version between would
run its old backend against a schema without what it reads, and a rollback
further than the version before meets the same trap: a deploy refuses both
("What a deploy refuses").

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

## What a deploy refuses

Every build finds which earlier versions its schema still serves, and the
backend's and the deployer's images carry the answer, their record.
`scripts/schema-record`, run by `scripts/build-images`, walks the version
tags of origin by their commits' times, from the build's own back, and
compiles each one's queries against the build's migrations as the check
above does. The time of the last one that passes is the boundary: the
schema serves a backend whose commit is as old, or newer. The script's
header says where the walk stops and what the reasons mean. It is a time
and not a version because a rollback is a new version on an old commit.

The database keeps the record of the newest build whose migration ran on
it, in the one row of `schema_record`. The migration step writes it after
the migrations and never replaces it with an older build's, so after a
rollback it still describes the schema. `nommie_app` can only read it.

Before the migration, a deploy takes the newer of the target's record and
the database's, which is the schema the deploy leaves, and goes on only if
that serves both the backend running and the target
(`deploy/scripts/serves`). Otherwise it is refused with nothing changed,
saying what is not served and what to deploy instead. The poller applies the
same rule, and deploys the newest version it can reach. Nothing overrides a
refusal: the way out is a version the schema serves or, before go-live, a
new database.

- A record made from the tags a checkout held (`--tags-as-held`) may miss a
  version. A deploy that relies on one warns.
- A deploy by commit is judged by its commit's time. For a commit between
  two versions that is wrong only when a column was both added and removed
  between them.
- A deploy cannot tell apart builds of one commit time, and lets one follow
  the other whatever their schemas. Two commits of `main` in one second are
  unlikely, but a build of uncommitted work carries its base commit's time:
  after editing the first migration, or removing from the schema, without
  committing it, reset local staging by hand.
- `scripts/test e2e --release` leaves local staging with the record of a
  scratch commit dated 2030 that serves every version, so no deploy there
  is refused until `scripts/staging reset`.

## What review must catch

Neither the check nor a deploy can see:

- a column whose type changes;
- a `NOT NULL` column added with no default, which the old backend's inserts
  leave out. Postgres refuses it on a table with rows, so the migration
  fails with the old version still serving; on an empty table it gets
  through;
- an enum that loses a value or is replaced;
- a column that keeps its name and changes its meaning.
