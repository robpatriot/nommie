# The deployer refuses a deploy the schema cannot serve

## Goal

A removal from the schema waits one release, so a deploy of the next
version, or a rollback to the one before, is safe. A deploy that skips a
version, or rolls back further, can leave a backend reading a table or a
column a later version removed. Today nothing stops that: the operator
guide asks for `scripts/check-removals` to be run by hand, and the poller
deploys the highest version it finds, skipping any released since its last
look.

This unit makes every image carry a record of which earlier versions its
schema still serves, makes the database record the newest schema migrated
into it, and makes every deploy, by a person or by the poller, refuse a
target whose schema would not serve the backends that run during and after
it. The poller, when the highest version is refused, deploys the newest
version it can reach instead, and goes on from there at its next look.

## Acceptance criteria

Terms used below:

- **A version's record**, carried by the images built from a commit: the
  commit's time, and the **boundary**, a commit time at or before it. The
  commit's schema serves a backend whose commit time is at or after the
  boundary. The record also says why the walk that made it stopped, and
  whether it was made from the tags the checkout held (`--tags-as-held`).
- **The schema record**, in the database: the record of the newest build,
  by commit time, whose migration job ran on that database.
- **R**: the backend running now, by its image's commit time. **T**: the
  target. **H**: the schema record. **N**: the newer of H and T by commit
  time; T when there is no schema record, and T when the two are equal.
- **N serves X** when X's commit time is at or after N's boundary.

### The record made by a build

1. `scripts/build-images` lists origin's version tags (by the pattern of
   `deploy/scripts/check-version`) and learns the commit time of every
   one before it walks. It walks them by commit time, newest first, among
   the tags whose commit time is at or before the build's commit's,
   compiling each one's queries against the working tree's migrations, as
   `scripts/check-removals <tag>` does. Tags with equal commit times are
   walked in descending version order. It stops at the first of:
   - a tag whose first migration differs from the working tree's (reason
     `first-migration`);
   - a tag whose queries do not compile (reason `removal`);
   - the 10th full version met in this walk, once it has passed (reason
     `limit`); candidates met on the way are checked and do not count
     towards the 10, and tags newer than the build are not met at all;
   - the end of the tags (reason `history`).
2. The boundary is the commit time of the oldest tag that passed, and its
   name is that tag's. When the first tag walked stopped the walk, none
   passed: the boundary is the build's own commit time and its name is
   `none`. With reason `history` every tag walked passed, or there was
   none: the boundary is 0 and its name is `all`. So every version tag
   whose commit time lies from the boundary to the build's commit time
   inclusive was compiled and passed. A test shows it with a rollback
   version: a high version tagged on an old commit, whose queries do not
   compile, lying in time between two that do, which walking by version
   order would pass in the wrong place.
3. The backend's image and the deployer's image both carry the record as
   labels, and the migration binary carries it too (criterion 10). A build
   of uncommitted work carries its base commit's time, as today.
4. When origin cannot be reached, or a tag's commits cannot be fetched
   from it, `scripts/build-images` fails before building, with a message
   naming `--tags-as-held`. With that flag it lists and walks the tags the
   checkout holds and fetches nothing, and the images say so in their
   record.
5. Fetching the tags needed never makes a full clone shallow and never
   removes from a shallow checkout the history it held (CI's lint compares
   the commit under test with its parent).
6. A build with no version tags among origin's gets reason `history`,
   boundary 0 and name `all`.

### The check made by every deploy

7. Before the migration job runs, `deploy/scripts/deploy` reads R (the
   backend service's image's commit time, when the service exists), T
   (the target backend image's record) and H (the schema record, through
   `psql` in Postgres's container as `nommie_app`, as the deploy's report
   is written). The deploy goes on only when N serves T, and N serves R
   when there is an R. Otherwise it exits non-zero before the migration
   job runs, with nothing changed, and says:
   - which of R or T is not served, by its tag and commit time;
   - N's tag, its boundary's name and time, and the reason its walk
     stopped;
   - with reason `removal` or `limit`: that a version from the boundary's
     name onwards, which the target serves, is to be deployed first;
   - with reason `first-migration`: on a public environment, the operator
     guide's "Start again with a new database"; on local staging,
     `scripts/staging reset`.
8. The deploy is refused, with a message saying which, when the target's
   image carries no record, when R's image carries no commit time, or when
   Postgres's container cannot be asked for the schema record. A database
   with no `schema_record` table, or one with no row, has no schema
   record, and that is no refusal.
9. When the record of N or T was made with `--tags-as-held`, the deploy
   logs a warning that its record may miss versions the checkout lacked,
   and goes on.
10. The migration job, after applying the migrations, writes its own
    build's record as the schema record when there is none or the stored
    one has an older commit time; otherwise it leaves it. A failure to
    write it fails the job, and so the deploy, before any backend is
    replaced. A rollback therefore never lowers it.
11. The restricted role `nommie_app` may read `schema_record` and not
    change it.
12. A deploy by a person of a refused target is refused outright, with
    the message of criterion 7; it never deploys another version instead.
13. There is no flag or setting that lets a refused deploy through.
14. The rule is the same on local staging and on public environments.

### The poller

15. The poller considers, in descending version order, the accepted
    versions above both the running version's name (the backend service's
    `nommie.version`) and the version recorded as started automatically;
    above the recorded one alone when the running name is not a version;
    or the highest alone when neither is. So a version recorded as
    started, whether its deploy succeeded or failed, is never tried
    again, and nothing below it is tried either: as today, a newer
    version or a person follows. When the highest is the recorded
    version, the look stops as today. For each version considered it
    pulls that version's deployer image and reads its commit. A version
    built from the running commit stops the search: the environment runs
    it, as today. Otherwise it reads the version's record from the
    image's labels, reads H, and applies the rule of criterion 7. It
    deploys the first allowed one, as it deploys the highest today, and
    records it the same way. A refused version is not recorded as
    started, so the next look considers it again.
16. A look that refuses a version logs, once while nothing changes, the
    version refused and the version it deploys instead, or that no
    version it may deploy is found and the environment waits for a
    person, naming the reason as in criterion 7.
17. A look that finds the same versions, the same running tag and the same
    schema record as the look before pulls no deployer image again.

### Status

18. `deploy/scripts/status` gains a line `schema:`, after `last
    deployed:`, giving the schema record as "<tag> serves back to
    <boundary name> (<boundary time>)", the time as
    `%Y-%m-%dT%H:%M:%SZ` in UTC; as "<tag> serves every earlier
    version" when the boundary is 0; as "<tag> serves no earlier version"
    when the boundary's name is `none`; each with ` (tags as held)`
    appended when so made. It reads `none` without a schema record,
    `unknown` when it cannot be read, `-` when not deployed. The tag is
    the image tag the schema record holds.

### This unit's own first deploy

This unit adds `schema_record` to the first migration, so its first build
records reason `first-migration` against every existing tag and serves no
earlier version. That is expected, not a defect:

- A deploy of it over public staging is refused by its own check, with
  the message naming "Start again with a new database". Public staging's
  poller runs the version before this unit, which does not step: it
  starts the deploy, the deploy is refused, and the version is recorded as
  started. A person then starts again with a new database, deploying this
  version, and resumes polling.
- Local staging on the development machine is refused the same way until
  `scripts/staging reset`.
- CI's end-to-end runs start from an empty staging and are not refused.

No document describes this one-off; the refusal's message is the guide.

### Unchanged

19. A deploy of the next version, or a rollback to the version before,
    on an environment whose schema record is of the version running, is
    allowed whenever the removal rule (`docs/schema.md`) was kept.
20. A first deploy, with no backend service and no schema record, is
    allowed.
21. `scripts/check-removals`, run by `scripts/lint`, behaves as today.

## Decisions

1. **A record made at build of which earlier versions a schema serves,
   compared by commit time.** ADR. The record reuses `sqlc compile` of
   `scripts/check-removals`, the check that already defines the removal
   rule. It is a commit time, not a version, because a rollback is a new
   version tagged on an older commit: `deploy/scripts/order` already
   orders by commit time for that reason. Rejected: recording the columns
   each version reads and checking them against the live database (a
   second, harder way to decide what a query needs); compiling the
   running version's queries in the deployer (needs `sqlc` and both
   versions' files in its image); deploying every version in turn.
2. **Two checks, joined in one rule: N must serve both R and T.** During a
   forward deploy R runs against T's schema; after a rollback T runs
   against the newest schema the database ever had, which may be newer
   than R's. ADR, with decision 1.
3. **The schema record lives in the database, one row, moved only
   forward, written by the migration job.** It lives and dies with the
   data, so a database started again has none. Written in the job, after
   the migrations, so that a deploy killed after migrating cannot leave a
   record older than the schema. Rejected: a Swarm config beside the
   poller's record, which outlives a removed volume and drifts from the
   data. ADR, with decision 1.
4. **The record is made by `scripts/build-images`, for every build.**
   Images are built per commit before a version is tagged on it, and the
   emergency path builds images on the development machine; both must
   carry a record. Rejected: making it at publish, which leaves locally
   built images with none.
5. **The walk stops after the 10 most recent full versions.** It bounds
   each build's tag fetches as history grows. A record that stops at the
   limit is conservative, never unsafe; the poller steps across a gap
   wider than the window. Rejected: no limit (build time grows with
   history); a window of time (cost varies with release frequency).
6. **The build lists origin's tags itself, and fails without them unless
   told `--tags-as-held`.** The commit-time boundary is safe only when
   every version tag in its span was checked, and a checkout's tags go
   stale. The flag is for an emergency with GitHub unreachable; its
   images say so, and a deploy of them warns. Rejected: warning and using
   local tags, which fails open quietly.
7. **The poller deploys the newest version it can reach.** Nothing alerts
   on a stalled environment, and the deployer holds what it needs to take
   the safe step. A person is refused outright: they named a version.
   Rejected: the poller refusing and waiting for a person.
8. **No override.** A refusal means queries that do not compile against
   the schema they would meet. The way out is always an allowed deploy, or
   before go-live a new database.
9. **Local staging applies the same rule.** It rehearses production and its
   data is throwaway; a refusal there costs a `scripts/staging reset`.
   CI's end-to-end runs start from an empty staging. Rejected: skipping
   the check on local staging, which leaves it unrehearsed on a real
   swarm.
10. **A deploy by commit is judged by its commit time.** That is exact for
    versions. For a commit between two tags it is wrong only if a column
    was added and removed again between them, which the removal rule
    makes unlikely; exactness would need the compile in the deployer.
    Recorded in the ADR's consequences.
11. **Record 58 amended.** Its consequence "A deploy that skips a version
    is not guarded", and its rejected alternative of guarding skips, change
    to point to the new record. ADR, amends record 58.

## Affected

### Binding

- `scripts/build-images`: the record of criteria 1–6; the flag
  `--tags-as-held`; its `--help` text. Its existing flags behave as
  today. `--check` builds nothing and makes no record (it neither lists
  nor fetches tags).
- Labels on `nommie-backend` and `nommie-deployer`:
  `nommie.commit-time` (both), `nommie.serves-from` as
  "`<boundary time> <boundary name> <reason>`", and `nommie.tags-as-held`
  as `yes` or `no`.
- `internal/storage/migrations/0001_initial.sql` (edited in place, before
  go-live): table `schema_record`, one row, holding the build's tag, its
  commit time, the boundary's time and name, the reason, whether made
  from tags as held, and when it was written. Its `Down` drops it.
- `nommie_app` has SELECT alone on `schema_record`
  (`internal/storage/migrations/role.go`).
- `cmd/migrate`: writes the schema record after `migrations.Apply` and
  before `GrantRole`, by criterion 10. The values reach it built into the
  binary with the linker's `-X`, so that the job's stack files change
  nothing: the image tag (`cmd/migrate` gains the `commit` variable the
  Dockerfile already sets for every command), the commit time, the
  boundary's time and name, the reason and tags-as-held. `COMMIT_TIME`
  moves into the build stage beside `COMMIT`, after the module layers;
  like `COMMIT` it changes with every commit, so no cached layer is lost,
  and the Dockerfile's comment says so. The tag stored, printed by
  criteria 7 and 18, is the image tag: a commit, or
  `<commit>-dirty-<time>`.
- `deploy/scripts/deploy`: the check of criteria 7–9, after Postgres is
  healthy and before `run_job migrate`. Its header comment describes it.
- `deploy/scripts/poll`: criteria 15–17; its header comment.
- `deploy/scripts/status`: the `schema:` line of criterion 18; its header.
- One script holding the rule, used by both `deploy` and `poll`, so the
  two never disagree: given R's commit time (or none), T's record and H
  (or none), it prints allowed or the refusal of criterion 7.
- CI: the job that runs `scripts/build-images` (`staging-build` in
  `.github/workflows/ci.yml`) sets up Go, with its cache, since `sqlc`
  runs through `go tool`. No other job's behaviour changes.
- Documents, by `.claude/rules/docs.md`: `docs/schema.md` ("The check"
  and what a deploy refuses), `docs/public-environments.md` ("Rolling
  back"), `docs/operator-guide.md` (deploying in order, the refusal's
  messages, the `schema:` line, starting again), `docs/deployment.md` (the
  scripts table, `scripts/build-images`), `docs/open-work.md` (the item
  "The deployer refusing a deploy the schema cannot serve" is removed, and
  the build time added on the staging path is noted under "Test speed").
- A new ADR (decisions 1–3, 5, 6, 10) and record 58 amended (decision 11).

### Suggested shape

- The walk as a script of its own, `scripts/schema-record`, which
  `scripts/build-images` calls and which prints the label value, so that it
  is tested apart from a Docker build. It reuses `scripts/check-removals
  <tag>`; that script's exit code does not tell a first-migration skip
  from a pass, so either it gains an exit code for the skip or the walk
  compares the first migration itself before calling it.
- Learning every tag's commit time: list origin's tags with `git
  ls-remote --tags origin 'v*'` (peeled commits, as
  `scripts/fetch-release-tag` reads them), then fetch the tags' commits
  without their trees, `git fetch --filter=tree:0 --no-tags origin
  'refs/tags/v*:refs/tags/v*'`, which brings commit objects alone (a few
  kilobytes for hundreds of tags) and no depth, so neither a full clone
  nor CI's shallow checkout loses history. `git log -1 --format=%ct <tag>`
  then gives each time, and `git archive <tag>` fetches the queries'
  trees from origin as it needs them. A full clone that already holds a
  tag needs nothing fetched. If the filter misbehaves in a shallow
  checkout, a depth-1 fetch of each tag as it is walked, as
  `scripts/fetch-release-tag` does, is the fallback, with the commit
  times read once fetched: walking stays by commit time only if every
  tag's time is known first.
- `deploy/images.hcl` gains the build arguments `SERVES_FROM` and
  `TAGS_AS_HELD`; `deploy/Dockerfile.backend` passes them to the linker
  with `-X` beside `main.commit` (declared beside `COMMIT`, so that the
  module layers stay cached) and as labels in the final stage;
  `deploy/Dockerfile.deployer` as labels, and `COMMIT_TIME` too.
- The rule script: `deploy/scripts/serves`, taking the three as arguments
  and exiting 0 allowed or 1 refused with the message on standard output.
- Reading H: a function in `deploy/scripts/environment-state`, beside the
  others both `deploy` and `poll` source, finding Postgres's one running
  container as the report's write does and running one `SELECT` with
  `to_regclass('schema_record')` first, so that a missing table reads as
  no record and any other failure as unreadable.
- The schema record's write in Go: a function in
  `internal/storage/migrations` (an `INSERT … ON CONFLICT … DO UPDATE …
  WHERE schema_record.commit_time < EXCLUDED.commit_time`), called by
  `cmd/migrate`, so that it is tested against a real database in that
  package.
- The poller's cache of criterion 17: the verdicts of the last look, keyed
  by the list of versions considered, the running tag and the schema
  record, as `found_running` is kept today.
- Version order for the poller: `deploy/scripts/highest-version` gains a
  way to print every accepted version in order, or the poller sorts them
  the same way.

## Open questions

None.

## Tasks

- [ ] `scripts/schema-record` (or its equal) and its use in
      `scripts/build-images`, with `--tags-as-held`
- [ ] Labels and build arguments in `deploy/images.hcl` and both
      Dockerfiles; the record in the migration binary
- [ ] `schema_record` in `0001_initial.sql`; `nommie_app`'s rights on it
- [ ] The schema record's write in `internal/storage/migrations` and
      `cmd/migrate`
- [ ] The rule script and reading H in `environment-state`
- [ ] The check in `deploy/scripts/deploy`
- [ ] Stepping and its log lines in `deploy/scripts/poll`
- [ ] The `schema:` line in `deploy/scripts/status`
- [ ] CI: Go set up in `staging-build`
- [ ] Callers of `scripts/build-images` that run without origin given
      `--tags-as-held`: the scratch repositories made by
      `internal/stagingcheck/release_test.go` and
      `internal/stagingcheck/releasepublish_test.go` (`buildRun`). They
      hold no tags, so the record is `history`, boundary 0, as a build
      with no versions gets; the deploy's warning of criterion 9 is
      expected in their output. Any other caller found without origin is
      treated the same way and noted
- [ ] Tests from the acceptance criteria, by the test engineer
      (`internal/deployscripts`, `internal/storage/migrations`,
      `internal/stagingcheck` where a real swarm is needed)
- [ ] Documents and open-work as listed under Binding
- [ ] The new ADR and record 58 amended
- [ ] Measure the time the walk adds to `scripts/build-images` on this
      machine, with origin's tags as they are, and note it in
      `docs/open-work.md` under "Test speed"
- [ ] `scripts/generate --check` (by a second `scripts/generate`),
      `scripts/vuln`, `scripts/test e2e`
- [ ] Review by the `code-reviewer`

## Notes
