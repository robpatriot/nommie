# Test speed

An open line of work, not placed in the order of work. Each open point is a
decision to raise before any work.

## Where the time goes

Every CI job starts at once, and a job's setup steps cost seconds; its test
steps are nearly all its time.

**The figures.** Before a session's work, run `scripts/test-timings ci` and
`scripts/test-timings local`, then read `.test-timings/timings.md`: the time
of each job and test step on the newest run of `main` that restored warm
caches and on this machine, side by side, and the slowest Go packages and
tests and browser tests of each local run. `ci --branch NAME` reads a pull
request's run instead, to compare with `main` before a merge. The file does
not show CI's times by test: its logs hold only `scripts/test`'s summary.
Locally each `scripts/test e2e` step builds the images through local
staging, where CI builds them once in `staging-build`, so the local
`staging-deploy` and `staging-browser` rows each include a build and
`scripts/build-images` has no local figure. Each half is one run: times vary by several seconds from run to
run ("Ways to measure").

**What gates a run.** The ruleset on `main` requires `checks` (`lint`,
`backend-tests` and `frontend-tests`), `vulnerabilities` and `staging`
(`staging-build`, then `staging-deploy` and `staging-browser` at once), so a
merge waits on the slowest of `lint`, `backend-tests`, `frontend-tests` and
the staging jobs, whose budget is
about 3.5 minutes. On `main`, `publish` waits on every job but
`monitoring`, so the run that matters is the slowest of `release-test`,
`release-publishing` and `staging`, then `publish`; a version's tag waits
on `publish` alone. Nothing waits on `monitoring`, which runs only on
`main` and stays optional: a fault in it must not hold up a release.

**Local runs are a fair proxy by relative size.** The end-to-end suites wait
on Docker, deploys and time limits rather than on CPU, so they take about as
long locally as on CI. The backend suite runs its tests at once, so its
time depends on the cores: `scripts/test-timings local` pins it to four, as
CI has.

**What paces each suite.**

- **Release:** two jobs at once. `release-test` starts staging, then
  runs `TestReleaseDeployVersions` alone: four deploys of about 19 s each
  (three versions, then the restoring one), each mostly Swarm replacing
  two backends one at a time, with the stack file's five-second monitor
  for each. `release-publishing` starts no staging; it is paced by the
  subtests of `TestReleasePublishVersion`, four at once beside the others,
  and on CI its public build test builds every image from a cold cache.
- **Monitoring:** resetting and starting staging, then its Go tests, run
  one at a time by design, since they share one monitoring stack. A run
  brings monitoring up from nothing twice, in `UpDeploysTheStack` and
  `UpMakesTheMissingSecret`; most of each other large test is waiting for
  a line to reach Loki.
- **End to end:** building the images once, then two jobs at once, each
  starting staging from them. The deploy job's tests run in series on one
  stack, and five of them run real deploys that mostly wait for Swarm. The
  browser tests run at once, each on a worker of its own; the slowest waits
  on the app's silence limit and on Chromium's dead-connection check, so
  most of its time is waiting, not rendering. Both jobs take about the same
  time, so the staging path is set by both.
- **Backend:** the unit tier is paced by `internal/deployscripts` ahead of
  `internal/ai`, and takes several times as long with an empty build
  cache; the integration tier is paced by `internal/api`. On CI the step
  starts from the Go caches that each push to `main` saves under its commit
  (`gh cache list`), and is far slower from a cache that lacks most of the
  code.

## Next

- **The staging path.** `staging-build`, then the slower of
  `staging-deploy` and `staging-browser`, sets the merge time, and
  `backend-tests` is close behind. Open:
  - Whether `staging-browser` needs Go's setup, which costs a few seconds.
  - Starting staging within the test step.
- **The release jobs on CI.** Read the first run on `main` that has
  `release-publishing` (`scripts/test-timings ci`): if either release job
  ends after `staging`, that job sets when `publish` starts, and is the
  next point to raise.
- **Monitoring**, the second step of this burst, agreed: drop
  `TestMonitoringUpMakesTheMissingSecret`; cut
  `TestMonitoringOnlyTheEnvironmentsStacksArrive` to its check that every
  stream belongs to the environment's stacks, without the planted
  containers; merge `TestMonitoringLogsPrintsServiceAndQueryLines` into
  `TestMonitoringLogsThroughTheDeployer`, which runs the command as a
  host does; fold `TestMonitoringBackendLineArrivesOnceWithItsTask` into
  `TestMonitoringEveryServiceHasLines`, which already waits for a marked
  call; and pull the monitoring images (Grafana, Loki, Alloy and logcli,
  about 3.2 GB unpacked, never cached on CI) while staging starts. The
  job stays optional. The rest of the suite is kept: start-up, sign-in and
  access, no published port, no email in logs, hardening, and the site
  surviving monitoring's stop.
- **Integration tier.** A test AI player for
  `TestAIDueFollowsTheSeatToActThroughAGame` in `internal/gameservice`,
  for determinism, not speed. It plays one person against three AI
  players, for up to 2,000 moves, until it has seen every kind of
  hand-over between them, and the person moving twice in a row needs the
  AI players to win a bid or a trick. The agreed approach: a test AI player
  with simple, known behaviour, kept in test code, and the game service
  taking the players of AI moves as a dependency of its constructor, passed
  to `ai.TakeTurnWith`; production passes none and plays every seat by its
  labels. The list of personalities a host can choose is not changed. The
  whole-game API test and the AI's own tests keep the real AI players. Find
  the tests of this kind and propose the change before starting it. The
  `advanceUntil` callers in that package wait for something a move or two
  away and need no change.

## Open

- Whether the server should leave small answers uncompressed in production
  (`connect.WithCompressMinBytes`): a change of behaviour.
- A run's peak of test databases and connections. `scripts/databases`,
  `deploy/compose.dev.yaml` and `docs/worktrees.md` give about 45 and about
  sixty, measured while the batches ran one after another. With them at
  once, a 4-core cloud session peaked at about 20 and 32. On the
  development machine the peak may approach the sum of the two batches':
  measure it there, sampling `pg_database` and `pg_stat_activity` during a
  run, and correct the three figures. The cap of 150 and
  `max_connections=500` leave room for double.

- **Coverage against time on the staging path.** Dropping the deploy test
  that reloads Caddy with a changed Caddyfile saves its time from the deploy
  job only; the browser job would then set the pace. Dropping the
  dead-connection browser test saves little, since the browser step is
  mostly waiting. Each removal loses a check that no other test makes, so
  each is a decision to raise first.

## Tried and set aside

Reopening any of these is a decision to raise first.

- **Fewer requests in the API's whole-game test** (reading the game after a
  move as the next seat): the mover would not read its own move back in
  three moves out of four, and that a player sees the result of its own
  move at once is what the test is for.
- **The race detector off** for the whole-game API test, which runs a real
  server and is where the detector has most to find. For a trial, change
  which group a package falls in within `scripts/test`, and revert it.
- **More slots for parallel tests** (`-parallel 64`): runs exhausted the
  cap of 150 test databases.
- **One deploy shared by the two deploy tests:** would save about 5 s and
  turn two criteria into one test.
- **A cache of the Playwright browser:** 3 to 4 s at most, before the cost
  of restoring the cache.
- **Dropping the silent-bid fault test,** or folding it into the
  dead-connection one. A move's call has no time limit of its own, so a
  bid sent on a dead connection is freed only when Chromium fails the
  call; no other test shows that. The dead-connection test has no move
  in flight when the path dies.
- **Keeping the backend-replacement monitoring test** (18 s): the one
  restart a deploy makes every time, set aside with the other tests of
  lines through a restart.
- **Shorter health-check intervals for monitoring**, to come up faster:
  more frequent checks in production for a test's sake.
- **A shorter monitor or health interval for the backends' rolling
  update**, to make the release test's deploys faster: production
  settings changed for a test's sake.
- **Skipping the release test's restoring deploy on CI** (about 20 s): the
  test would differ between CI and a local run, for a saving that moves
  `publish` only if `release-test` ends after `staging` on CI.
- **Running the read-only monitoring tests at once:** they share one
  monitoring stack that other tests stop and start, so the suite would
  need restructuring for perhaps 20 s, too much for infrastructure that
  is not critical.
- **`publish` waiting on `monitoring`:** monitoring is not critical, and
  a fault in it, such as Docker Hub failing to serve an image, would hold
  up a release.
- **Caching base images between CI runs.** The saving is small, and a
  cache keyed on our own files keeps an upstream security update out of
  our builds until those files change. A weekly key limits that, but the
  saving is still small, so it is not worth the staleness.
- **Building the Go binaries on the runner, outside Docker.** It would
  remove most of the backend and fake identity provider compiles from the
  build, but the images would no longer be built from their pinned Go
  image, two build paths would have to agree, and it changes how images
  are made, which needs an ADR. Rejected for these costs; reopening it
  needs a decision first.

## Ways to measure

- **Run to run:** the integration tier's batches run at once and take CPU
  from each other, so measure the full run, not a package alone, before
  calling a change a gain. Times vary by several seconds: take more than
  one run, and discard the first after a change of flags, since it
  compiles.
- **What a run waits on** depends on the machine: in a 4-core cloud session
  it was CPU, the race detector at least a quarter of it; on the
  development machine the whole-game API test waited on Postgres round
  trips as much as it worked. An execution trace shows the waits (`-trace`,
  then `go tool trace -pprof=net`); a CPU profile alone does not.
- **Timing a run by test:** `scripts/test backend --integration --verbose --
  -json` prints `go test`'s events; those that end a test or a package
  carry its elapsed time. Without `--verbose` the script prints only its
  summary, which is all CI's logs hold: they give no time by test.
- **Counting statements:** set Postgres's `log_statement` to `all` for one
  run, then count the lines `docker logs` shows matching
  `LOG:  (execute [^:]*|statement):`. The driver logs `execute` with the
  statement's name before the colon. Reset the setting afterwards.
- **CI step times:** `scripts/test-timings ci`, with `--run ID` for a
  run of choice. For a step's log, use
  `gh api repos/{owner}/{repo}/actions/jobs/<job id>/logs`.
- **Four cores locally, like CI:**
  - run `scripts/test` under `taskset -c 0-3`;
  - in the background, run
    `docker events --filter type=container --filter event=start --filter label=com.docker.stack.namespace=nommie-local --format '{{.Actor.ID}}'`
    piped to `docker update --cpuset-cpus 0-3 <id>`. The field is
    `.Actor.ID`; `.ID` fails.
  - Check afterwards with
    `docker inspect --format '{{.HostConfig.CpusetCpus}}'`.
- **Browser runs:** `-v` prints Playwright's per-test times, and the
  number of workers after `--` overrides the config's without editing it:
  `scripts/test e2e --browser -v -- --workers=1`. Each `scripts/test e2e`
  but `--publishing` resets and restarts local staging, which is one for
  the whole machine, behind a lock.
- **A deploy's step times:** `deploy/scripts/deploy` timestamps its log lines.
  To redeploy the running staging,
  `BACKEND_REPLICAS=2 IMAGE_TAG=<running tag> deploy/scripts/deploy local`.
  Read the tag from `docker service inspect nommie-local_backend`.
- **A changed deploy without a rebuild:** `docker tag` the four images
  under a new tag and deploy that tag. Remove the tags afterwards.
- **Cold builds:** `--no-cache` gives each build an empty cache mount of
  its own, so it cannot time builds that share a cache. Time those
  without it: give the mounts fresh ids, the same in every Dockerfile
  that shares them, and change an `ENV` line after the first `FROM` so
  that the steps run again.
- **Machine state:** stale BuildKit cache mounts hold only disk space;
  `docker builder prune` clears them, along with the rest of the build
  cache.
