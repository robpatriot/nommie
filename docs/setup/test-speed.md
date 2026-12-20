# Test speed

An open line of work, not placed in the order of work. Each open point is a
decision to raise before any work.

All work on this track runs on Opus, implementation and design alike.
Whether a unit has a design session of its own, and whether any of it runs
on Fable, is decided unit by unit, when the unit starts.

## Where the time goes

Measured on 19 and 20 December 2026 (the monitoring row after Grafana joined
its tests). Every CI job starts at once, and a job's setup steps cost
seconds; its test steps are nearly all its time.

**What gates a run.** The ruleset on `main` requires only `checks` (`lint`
and `backend-tests`) and `vulnerabilities`, so a merge waits on
`backend-tests`, about 4 to 4.5 minutes. `staging` is no required check: a
failure there shows only on `main`, where it stops `publish`. On `main`,
`publish` waits on every job but `monitoring`, so the run that matters is
`staging` then `publish`, about 6.5 minutes. `monitoring` runs on to about
11 minutes, but nothing waits on it.

| Job | Runs on | Test step | CI | Locally (16 cores) |
|---|---|---|---|---|
| `monitoring` | PR and `main` | `scripts/test e2e --monitoring` (builds the images) | 635 s | 617 s |
| `staging` | PR and `main` | `scripts/build-images`, then `scripts/test e2e` | 50 to 58 s, then 217 to 275 s | 207 s for the second |
| `backend-tests` | PR and `main` | `scripts/test backend` | 197 to 275 s | 158 s |
| `release-test` | `main` | `scripts/test e2e --release` (builds the images) | 153 to 166 s | 154 to 167 s, pinned to four cores |
| `lint` | PR and `main` | `scripts/lint`, then `scripts/test frontend` | 35 to 50 s, then 37 to 51 s | |
| `vulnerabilities` | PR and `main` | `scripts/vuln` | 15 to 22 s | |

**Local runs are a fair proxy by relative size.** The end-to-end suites wait
on Docker, deploys and time limits rather than on CPU, so they take about as
long locally as on CI; the backend suite is about 1.5 times faster locally.

**Monitoring:** about 40 s resets and starts staging; the rest is its Go
tests, run one at a time by design, since they share one monitoring stack.
Grafana's two tests that take the site down and up again add about 85 s.
Before Grafana, the largest were `LinesSurviveDownAndUp` 49 s,
`OnlyTheEnvironmentsStacksArrive` 37 s (a fixed 30 s wait to show that a
stranger's line never arrives), `LogsThroughTheDeployer` 30 s,
`SiteDeployReplacesNoMonitoringTask` 28 s, `AutomaticDeployContainer` 26 s,
`UpDeploysTheStack` 21 s, `LinesSurviveABackendReplacement` 21 s and
`LinesSurviveAnAlloyRestart` 18 s. Each test brings monitoring up and down
itself.

**End to end (207 s):** about 34 s starts staging, the images already built;
about 92 s is the Go deploy check, one test after another
(`DeployWithBrokenCaddyfileFails` 28 s, `DeployLockAndHold` 15 s,
`DeployWithFailingMigrationLeavesBackends` 12 s,
`DeployAgainWithNothingChanged` 9 s, mostly waits for Swarm to settle);
about 81 s is the browser tests, paced by the whole-game test. Each
end-to-end job resets and starts staging afresh, 35 to 40 s each, three
times on `main`.

**Backend (158 s):** the unit tier ends at about 133 s, paced by
`internal/deployscripts` (about 130 s); the integration tier takes about
25 s, paced by `internal/api` (17 s). Every other package finishes within
17 s.

## internal/deployscripts

- 153 of its 161 top-level tests do not call `t.Parallel()`; alone they
  take 69 s. The 8 parallel ones start after them.
- Two parallel tests, `TestDeployPublishesWhenThePollerIsDown` and
  `TestDeployWaitsForThePoller` ("a poller that does not run"), each wait a
  real 60 s: `deploy/deploy` waits `POLLER_TIMEOUT` (60, hard-coded) for the
  poller, and the fake Docker reports it never running.
- 69 + 60 s is the 129 s measured.
- The tests look isolated (their own temporary folders, the environment
  passed to each command, no `t.Setenv`), and no project rule asks for
  serial tests.

The options:
- A. Make the tests parallel: about 60 to 65 s, by estimate.
- B. Let the environment override `POLLER_TIMEOUT` (60 stays the default),
  with tests passing a second or two; the test that the deploy waits about
  60 s then checks the time limit it was given. With A, about 20 s, and the
  `backend-tests` job on CI about 1.5 to 2 minutes.

Open decision: is a `POLLER_TIMEOUT` that tests can set acceptable in
`deploy/deploy`? The recommendation is yes, A and B together.

## Next

- After `internal/deployscripts`: the monitoring tests, then the
  end-to-end jobs.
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

- The monitoring tests. The levers: shorter fixed waits, and tests sharing
  one `up`. Either changes the monitoring track's tests.
- Whether `staging` should be a required check, and if so, whether to split
  it in two: the deploy check and the browser part.
- A Go cache that stays current. Each Go job's key hashes `go.mod` and
  `go.sum` alone, so a key is saved once and then restored unchanged while
  the code moves on, and each run compiles more of the app's own packages.
  A key naming the commit, with the job's prefix as a `restore-keys`
  fallback, would have every push to `main` save a fresh one. Its cost is
  cache storage (10 GB a repository, the oldest evicted first).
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
- **Removing the whole-game browser test.** It runs beside the fault file,
  so removing it saves at most 12 s, and the comment above it lists what it
  alone covers. A test of the start and one from a near-end fixture would
  reach no 2-card round: rounds 1–2 and 25–26 all deal 12 or 13 cards. If
  it is ever the critical path, design instead: rounds 1–2 and 25–26 in the
  pages, the middle rounds through the API with each person's session
  cookie, the pages left open.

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
- **CI step times:** `gh api repos/{owner}/{repo}/actions/runs/<id>/jobs`
  gives each step's start and end. Documents-only runs skip every step,
  so filter them out (`scripts/build-images` near 0 s). For a step's
  log, use `gh api repos/{owner}/{repo}/actions/jobs/<job id>/logs`.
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
  resets and restarts local staging, which is one for the whole machine,
  behind a lock.
- **A deploy's step times:** `deploy/deploy` timestamps its log lines.
  To redeploy the running staging,
  `BACKEND_REPLICAS=2 IMAGE_TAG=<running tag> deploy/deploy local`. Read
  the tag from `docker service inspect nommie-local_backend`.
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
