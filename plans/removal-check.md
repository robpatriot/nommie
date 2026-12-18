# The check of the removal rule

## Goal

During a deploy the old backend and the new one share one database, and
the migration runs before either is replaced. A migration may therefore
remove a table or a column only when the version already deployed had
stopped using it: removing waits one release.

This unit builds the check of that rule. It compiles the queries of the
highest full version against the schema of the change in hand, with `sqlc`
and no database, and fails the lint when one no longer compiles. It also
settles the open question of whether `sqlc` can do that (it can, see
"Decisions"), and writes down what the check cannot see.

## Acceptance criteria

`scripts/check-removals [BASE]` is the check. "The base" is the commit whose
queries are compiled; "the schema" is every `.sql` file of
`internal/storage/migrations` in the working tree, committed or not.

Exit status: 0 passed or skipped, 1 refused or failed, 2 usage error.

1. With the base's queries and a schema they all compile against, the
   script exits 0.
2. When the schema lacks a column that a query of the base names, because
   a second migration file drops it (`ALTER TABLE … DROP COLUMN`), the
   script exits 1 and its output names the query file and the column.
3. The same holds for a table dropped by a second migration file
   (`DROP TABLE`), with the table named.
4. The same holds for a column renamed by a second migration file
   (`ALTER TABLE … RENAME COLUMN`), with the old name named.
5. A second migration file that only adds a table or a nullable column
   passes: exit 0.
6. The queries compiled are the base's, not the working tree's. With a
   working tree whose queries no longer name a column and whose second
   migration drops it, the script still exits 1 while the base's queries
   name it; and exits 0 against a base whose queries do not.
7. With no argument, the base is the highest full version among the
   repository's tags, by the order of `deploy/highest-version releases`: a
   candidate (`v2027.3.2-rc.1`) is never the base, and `v2027.3.10` is above
   `v2027.3.9`. The script prints which version it compared with.
8. With no argument and no full version among the tags, the script exits 0
   and prints that there is no version to compare with.
9. With an argument, the base is that commit, tag or not. An argument that
   is not a commit in the repository exits 1 with a message that says to
   fetch it. More than one argument exits 2.
10. When `internal/storage/migrations/0001_initial.sql` in the working tree
    differs from the base's copy, or the base has none, the script exits 0
    without compiling and prints that the first migration was edited, so
    the database is recreated and the rule does not apply. This holds even
    when a query of the base would not compile.
11. A migration file that holds the word `CASCADE`, in any letter case, is
    refused: exit 1, naming the file and the line. This refusal comes
    before criterion 10's skip and applies whether or not the first
    migration was edited. The check reads line by line:
    - `ON DELETE CASCADE` and `ON UPDATE CASCADE` written on one line, with
      any spacing between the words, are not refused;
    - `DROP TABLE … CASCADE`, `DROP TYPE … CASCADE`,
      `ALTER TABLE … DROP COLUMN … CASCADE` and `TRUNCATE … CASCADE` are
      refused, in the `Up` section or the `Down` section alike;
    - `ON DELETE` on one line and `CASCADE` on the next is refused, and the
      message says to write the two on one line;
    - the word inside a `--` comment is not refused: what follows `--` on a
      line is not read.
12. The script fetches nothing and writes nothing inside the repository:
    after any run `git status --porcelain` is unchanged, and a run with no
    remote reachable behaves the same.
13. `scripts/lint` runs `scripts/check-removals`, passing the value of
    `REMOVALS_BASE` as the base when it is set and non-empty, and fails
    when the check fails.

`scripts/fetch-release-tag` is what CI runs first.

14. In a repository whose origin has version tags, it fetches the tag of
    the highest full version, and that tag alone, so that
    `git rev-parse <that version>` then succeeds locally and no other
    version's tag exists locally. It prints the version.
15. When the origin has no full version among its tags, it exits 1 and says
    so. When the origin cannot be reached, it exits non-zero.
16. In the workflow `.github/workflows/ci.yml`, the `lint` job runs
    `scripts/fetch-release-tag` before `scripts/lint`, under the same
    condition as the lint step (not a documents-only change). Shown by
    reading the workflow, and by the job passing on the pull request.

Documents:

17. `docs/rewrite/open-items.md` no longer holds O-37, and
    `docs/rewrite/decisions.md` no longer says the point is to be
    confirmed or lists the check as one still to add.

## Decisions

1. **`sqlc compile` is the check, with a configuration made for the run.**
   **ADR**, together with decisions 2, 4, 5 and 6 as one record: the removal
   rule and how it is checked.
   Tried before this plan was written, with the queries of `v2026.12.9` and
   the schema of the time: a column removed by an edit or by a second
   migration, a dropped table and a renamed column each fail with the query
   file, line and name; an unchanged schema passes. `sqlc` 1.31.1 reads the
   schema and the queries from the two folders its configuration names, so
   one commit's queries and another's schema is only a matter of copying
   each into a temporary folder.
   - `sqlc compile` checks nothing unless the configuration has a `gen`
     section: without one it exits 0 on every broken schema. With one it
     checks and writes no file.
   - Rejected: a real Postgres with the schema applied and each query
     prepared against it. It would see more (decision 4), but needs a
     database in the lint job and something to extract and prepare the
     queries.

2. **The base is the highest full version among git's tags.** Several
   merges may wait between two releases, so `main` is not what is deployed.
   Candidates are passed over: production accepts full versions alone.
   `deploy/highest-version releases` already holds the order and is reused.

3. **The check script never uses the network; CI fetches one tag first.**
   The script reads the tags the repository has, as
   `scripts/check-api-breaks` reads the commits it has. CI's `lint` job
   checks out two commits and no tags, so `scripts/fetch-release-tag` lists
   the origin's tags, picks the highest full version and fetches that tag
   alone at depth 1. The repository is public, so it needs no credential.
   - A local run with stale tags compares with an older version. CI is the
     authority, and `git fetch --tags` brings a checkout up to date.
   - A release cannot slip past an open pull request: a version's commit is
     on `main`, and a pull request merges only when up to date with `main`,
     so its checks run again.
   - In CI, finding no full version is a failure (criterion 15): versions
     exist, so none found means the fetch went wrong, and the check would
     otherwise pass without comparing anything. The check's own quiet pass
     (criterion 8) is for a repository that has no version.
   - Rejected: fetching every version's tag at depth 1 in one line. Simpler,
     but the fetch grows with every release and candidate.

4. **Three changes pass the check and rest on review.** `sqlc` does not see
   them, and each breaks the old backend during a deploy and a rollback
   after it:
   - a column whose type changes;
   - a `NOT NULL` column added with no default, which the old backend's
     inserts leave out. Postgres refuses to add one to a table that has
     rows, so this usually fails at the migration step, with the old
     version still serving; only on an empty table does it get through;
   - an enum that loses a value or is replaced.
   A column that keeps its name and changes its meaning is a fourth, known
   before. They are listed in `docs/staging.md`.
   - Rejected: generating code from the base's queries against the old
     schema and the new, and failing when the query code differs. It would
     catch the changed type and not the `NOT NULL` column, and it fails on
     a harmless added column wherever a query selects a whole row, so it
     would need an override.

5. **`CASCADE` is refused in a migration, except in `ON DELETE CASCADE`
   and `ON UPDATE CASCADE`.** `DROP TYPE theme CASCADE` drops the column of
   that type with it, and `sqlc` passed that in the trial. Without
   `CASCADE` Postgres refuses to drop what something depends on, so every
   removal must be written out, where the check sees it.
   - The refusal is of the word, line by line, not of parsed statements:
     the two foreign-key forms are the only uses a migration needs, and a
     rule that simple cannot be slipped past by a statement spread over
     lines. It also refuses `TRUNCATE … CASCADE`, which no migration here
     should hold.
   - Rejected: refusing it only after `DROP` or `ALTER`, which needs the
     statements parsed to be sure.

6. **A deploy that skips a version is not guarded, and the release
   instructions say how to check one.** The check compares with the highest
   full version at the time of the merge. An environment that goes from a
   version straight to one two releases later, where the release between
   stopped using a column and the later one drops it, runs its old backend
   against a schema without the column for the length of the deploy, and
   cannot be rolled back one step. Nothing stops that deploy; it shows only
   as failed queries in the old backend's log.
   - It matters only when a skipped stretch holds a removal. Additions
     never hurt, and most releases change no schema.
   - The rule for releases: a version that removes something is tagged
     only once the version before it runs everywhere it will be deployed.
   - Any jump can be checked: in a checkout of the version to deploy,
     `scripts/check-removals <the version now running>` passes when the
     jump is safe.
   - Rejected for this unit, as much larger: the deployer compiling the
     running version's queries before it migrates, which needs `sqlc` and
     both versions' files in its image; and the poller deploying each
     version in turn in place of the highest.
   - To weigh again at step 12, when production is a second environment
     that may lag behind public staging.

7. **Before go-live the check skips when the first migration was edited.**
   Until go-live the schema is one file edited in place and a deployed
   database is recreated for any change to it (`docs/staging.md`, "A changed
   schema"), so no old backend ever runs against the changed schema and the
   rule protects nothing. Enforcing it would make each removal wait a
   release for no gain. Once the file is frozen at go-live the skip never
   applies.
   - Consequence: until go-live only the check's own tests exercise it.
   - Nothing yet refuses an edit to the first migration after go-live. That
     belongs to go-live and is recorded as a point to raise, not built here.

8. **The tests run the real `sqlc`.** The point of the check is what `sqlc`
   catches, so a stand-in would test nothing. The API check's tests use a
   stand-in for `buf` because Buf's rules are not this project's to test.

## Affected

### Binding

- **`scripts/check-removals [BASE]`**, new, executable, Bash as the other
  scripts: behaviour as criteria 1 to 12. It runs `sqlc` as
  `go tool sqlc`, the version `go.mod` pins, and no other way. Its header
  comment states the rule, the skip, the refusal of `CASCADE` and what the
  check cannot see, each in a sentence, citing no decision or open item.
- **`scripts/fetch-release-tag`**, new, executable: criteria 14 and 15. It
  takes no argument (any argument exits 2), reads the remote `origin`, and
  uses `deploy/highest-version releases` to choose.
- **`scripts/lint`**: one added call after `scripts/check-api-breaks`, with
  `REMOVALS_BASE` passed as `API_BASE` is. Its header comment names the new
  check.
- **`.github/workflows/ci.yml`**, job `lint`: one step running
  `scripts/fetch-release-tag`, before the lint step and with its `if`.
  `fetch-depth` stays 2. No other job changes.
- **Not to change:** `sqlc.yaml`, `scripts/generate`, `deploy/highest-version`,
  `deploy/check-version`, the schema, the queries and anything under
  `deploy/`. No new dependency.
- **Documents**, all in this unit:
  - `docs/staging.md`: a section "Removing from the schema" beside "A
    changed schema": the rule, what the check does and when it skips, the
    refusal of `CASCADE`, the changes it cannot see (decision 4) and that a
    database dump is taken before a migration that removes anything. Under
    "Deploying": the rule for releases and the command for checking a jump
    (decision 6).
  - `docs/architecture.md`, "Where a change goes", the schema's entry: one
    sentence that a removal waits a release once the schema is frozen,
    pointing to the section above.
  - `docs/staging.md`, the table under "Commands": a row for each of the
    two scripts, saying as `scripts/check-environments`' row does that
    `scripts/lint` runs the check. The new section says that a local run
    compares with the tags the checkout has, and that `git fetch --tags`
    brings them up to date, or `scripts/fetch-release-tag`, run by hand,
    the highest full version's alone. `docs/development.md` does not
    change.
  - `docs/testing.md`, the script tests' paragraph under "Tiers": that the
    removal check's tests run the real `sqlc`.
  - `docs/adr/`: one record, as decision 1 says.
  - `docs/rewrite/decisions.md`: in D-47's stage three, the sentence asking
    to confirm `sqlc` and citing O-37 goes; the skip, the refusal of
    `CASCADE`, the three changes not seen and the skipped version are
    stated or left to the ADR as `.claude/rules/rewrite.md` says. In D-46,
    the entry under "Checks still to add" goes.
  - `docs/rewrite/open-items.md`: O-37 is deleted and the status line no
    longer mentions it.
  - `docs/setup/deployment-stream.md`: step 11 lists the check as built and
    one unit left; "Open points" of step 11 gains the missing refusal of an
    edit to the first migration after go-live; step 12 gains the skipped
    version (decision 6) as a point to weigh.
  - `docs/setup/handover-to-claude-code.md`: the deployment track's status
    line.

### Suggested shape

`scripts/check-removals`:

```bash
set -euo pipefail
cd "$(dirname "$0")/.."

migrations=internal/storage/migrations
queries=internal/storage/queries
first=$migrations/0001_initial.sql

# usage: 0 or 1 argument, else exit 2

# 1. CASCADE, in every migration file, before anything else.
#    For each line: cut what follows --, delete every
#    ON (DELETE|UPDATE) CASCADE, then refuse the line if the word cascade
#    is still there (criterion 11).

# 2. The base.
base=${1:-}
if [ -z "$base" ]; then
  base=$(git tag --list 'v*' | deploy/highest-version releases)
  [ -n "$base" ] || { echo "no version to compare with"; exit 0; }
fi
git rev-parse --verify --quiet "$base^{commit}" >/dev/null || { ...; exit 1; }

# 3. The skip.
if ! git cat-file -e "$base:$first" 2>/dev/null ||
   ! git show "$base:$first" | cmp -s - "$first"; then
  echo "... the first migration was edited ..."; exit 0
fi

# 4. Compile.
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
git archive "$base" "$queries" | tar -x -C "$tmp"
mkdir "$tmp/schema"; cp "$migrations"/*.sql "$tmp/schema/"
cat > "$tmp/sqlc.yaml" <<EOF
version: "2"
sql:
  - engine: postgresql
    schema: schema
    queries: $queries
    gen:
      go:
        package: db
        out: out
        sql_package: pgx/v5
        emit_exported_queries: true
EOF
go tool sqlc compile -f "$tmp/sqlc.yaml" || { echo "... the rule ..."; exit 1; }
```

The `gen` options copy `sqlc.yaml`'s so that the queries are read as the
generated code reads them; `out` is never written.

`scripts/fetch-release-tag`:

```bash
version=$(git ls-remote --tags --refs origin 'v*' | sed 's|.*refs/tags/||' |
  deploy/highest-version releases)
[ -n "$version" ] || { echo "origin has no full version" >&2; exit 1; }
git fetch --quiet --no-tags --depth 1 origin "refs/tags/$version:refs/tags/$version"
echo "$version"
```

A pipeline hides `git ls-remote`'s failure from `set -e` unless `pipefail`
is set; an unreachable origin must not read as "no version" with exit 1 and
the wrong message, so capture the listing first and test its status.

Tests, in `internal/deployscripts`, beside `checkapibreaks_test.go` and
with its helpers (`newRepo`, `installFromScripts`, `writeFile`): a
temporary repository holding a small schema of two tables, one query file,
`deploy/highest-version` and the scripts under test, with tags made by
`git tag`.

The script runs `go tool sqlc`, which needs the project's `go.mod`, and the
temporary repository has none. A stand-in named `go` first on `PATH`, which
runs the real one in the project's root, keeps the script as it is:

```sh
#!/bin/sh
exec "$REAL_GO" -C "$PROJECT_ROOT" "$@"
```

`sqlc` is given the absolute path of its configuration, so the folder it
runs in does not matter. Measure what these tests add to
`scripts/test backend --unit` and to the `lint` job, and record both in
`docs/setup/test-speed.md` if either is more than a few seconds.

## Open questions

None.

## Tasks

- [ ] `scripts/check-removals`
- [ ] `scripts/fetch-release-tag`
- [ ] `scripts/lint` calls the check
- [ ] The `lint` job fetches the tag
- [ ] Tests for both scripts (criteria 1 to 15), written as
      `docs/testing.md` says under "Who writes the tests"
- [ ] Run the check in this checkout against the highest version and
      record the result and its time in Notes
- [ ] The ADR
- [ ] `docs/staging.md`, `docs/architecture.md`, `docs/testing.md`
- [ ] `docs/rewrite/decisions.md` and `docs/rewrite/open-items.md`
- [ ] `docs/setup/deployment-stream.md` and the handover's status line
- [ ] Review, then `scripts/generate --check` and `scripts/vuln`

## Notes
