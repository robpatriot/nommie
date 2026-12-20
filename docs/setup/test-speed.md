# Test speed

An open line of work, not placed in the order of work. Each open point is a
decision to raise before any work.

## How the run is shaped

`scripts/test` splits the integration run's packages into up to four `go
test` commands, with and without the race detector, and with and without
the property library's flags, and runs them at once. The batches take CPU
from each other, so the gain from running them at once is the idle time in
each batch's tail. Measure the full run, not a package alone, before
calling a change a gain. Times vary by several seconds between runs: take
more than one, and discard the first after a change of flags, since it
compiles.

What the run waits on depends on the machine. In a 4-core cloud session it
was CPU (the race detector at least a quarter of it). On the development
machine (16 cores) the whole-game API test waited as much as it worked, on
Postgres round trips. An execution trace shows the waits (`-trace`, then
`go tool trace -pprof=net`); a CPU profile alone does not.

## What is in place

- Only `TestAWholeGamePlayedThroughTheAPI` plays a game from its start to
  its finish. Each run plays one fixture game into the template
  (`internal/storage/storagetest`, about 1.3 s before any test starts); a
  test that needs a finished game, or one at the start of a late round,
  copies it with `storagetest.CopyFinished` in a few statements. Tests
  that check every move check short stretches: round 1 from the start,
  round 15 (the last 2-card round) into 16, and round 26 to the finish.
  `storagetest.Advance` takes a game a few moves on. The rule for keeping
  another whole game is in `docs/testing.md`.
- The simulator's tests run only when named (`docs/testing.md`, "Go").
- The client of `newGameEnv` asks for no compressed answers: gzip writers
  had been nearly 90% of the whole-game test's allocations.
  `TestACompressedAnswerReadsTheSame` reads one compressed answer.
- The tests of the API run in parallel, but
  `TestACallThatCannotReachTheDatabaseIsUnavailable`, which gives up a port
  and needs it to stay free.
- CI's `checks` job is a gate over two jobs that run at once: `lint`
  (lint, `scripts/generate --check` and the front-end tests) and
  `backend-tests` (`scripts/test backend`, with no Node set up). Each
  keeps its own Go cache (`actions/cache`, a key naming the job), since
  `setup-go`'s one key is saved by whichever job ends first.
- The browser tests run on two workers (`web/e2e/playwright.config.ts`), so
  the whole-game file and the fault file run at once; `fullyParallel` stays
  off and `retries` stays 0. The whole-game test may move the guest's game
  stream up to 20 times (`MOVES`): with the fault tests' connections in
  between, where a move lands is close to chance. The sign-in limit fits
  both files and the staging check, with room for one more person
  (`docs/testing.md`, "End to end").

- The release tests run in parallel (`docs/testing.md`, "End to end"):
  `TestReleaseDeployVersions`, the one that deploys, sets the pace, and
  the registry tests and the image build run beside it.
  `TestReleasePullImages` runs alone first (about 5 s), since it stops its
  registry and a fault proxy could take the freed port. `scripts/test`
  runs at most four at once (`-parallel 4`, CI's core count): unpinned on
  the development machine, sixteen at once timed out pushing to the one
  registry through the Docker daemon. Locally, pinned to
  four cores (19 December 2026, two runs), `scripts/test e2e --release`
  takes 154 to 167 s, the Go tests 113 to 120 s, and
  `TestReleaseDeployVersions` 104 to 111 s, which its line "release test
  took" gives. Playing a game through its second deploy added nothing
  measurable: before it, the same runs gave 110 to 118 s. Beside the
  others, the image build test took 34 to 52 s.
- The game played through that deploy, over three runs: the longest
  stream gap 18 to 29 ms and the longest stall 131 to 307 ms, against a
  limit of 2 s for each; 50 or 51 of the people's moves answered while old
  and new backends served together, 15 or 16 of them by an old one,
  against at least 15 and 5 of each; and that window 6.2 s long.

**The `staging` job's budget** is about five minutes, so that it can be a
required check. A new slow test goes to `release-test`, which runs only on
`main`, unless agreed otherwise (`docs/testing.md`, "End to end").

## Where the time goes now

Measured on 17 December 2026: locally on the development machine (16 cores,
one run of each, one suite after another), and on CI from two runs, a pull
request and the push to `main` that followed it.

**What gates a run.** On a pull request the required checks are `lint` and
`backend-tests`, which run at once, so a merge waits on `lint` (113 to 115
s). `staging` (234 s) is longer but not required. On `main`, `publish`
needs every other job, so the run is the chain `release-test` (365 s) then
`publish` (39 s): about seven minutes, against about four on a pull
request. `release-test` is the longest step in CI.

| Suite | CI | Locally |
|---|---|---|
| `scripts/test e2e --release` | 347 s | 197 s |
| `scripts/test e2e` (deploy check and browser part) | 155 to 183 s | 84 s and 118 s, run apart |
| `scripts/build-images` | 40 to 53 s | 5 s, every layer cached |
| `scripts/lint` | 32 to 38 s | 28 s |
| `scripts/test frontend` | 33 to 40 s | 12 s |
| `scripts/test backend` (unit and integration) | 68 to 88 s | 19 s and 24 s |
| `scripts/vuln` | 17 to 23 s | 2 s |
| `scripts/publish-images`, in `publish` | 18 s | |
| `scripts/generate --check` | | 1 s |

Each local `scripts/test e2e` part resets and starts staging, which is
roughly 20 to 40 s of its time; on CI the parts share one start. The local unit
tier includes compiling; warm it is about 6 s.

**The end-to-end jobs wait; they do not compute.** The ratio of CI to local
is about 1.8 for `release-test` and 3 for the front-end tests, which are
bound by CPU. More cores on the runner would barely move the e2e jobs.

- `release-test`, measured with its tests one after another:
  `TestReleaseDeployVersions` 81 s (real deploys and a rollback) and
  `TestReleasePublishVersion` 59 s, which is many subtests of 2 to 3.5 s,
  one for each registry failure it checks. The other tests are 5 to 13 s
  each. They now run at once ("What is in place").
- Deploy check: `TestDeployWithBrokenCaddyfileFails` 25 s,
  `TestDeployWithFailingMigrationLeavesBackends` 10 s,
  `TestDeployAgainWithNothingChanged` 7 s, all waits for Swarm to settle;
  everything else is under 4 s.
- Browser part: 78 s, on two workers. The whole-game test (78 s) is the
  longest and sets the pace; the fault file's three tests (36, 30 and 9 s)
  run one after another beside it.
- On CI, `scripts/build-images` is about a fifth of the `staging` job and
  runs before any e2e test.

**Integration is paced by `internal/api`** (16.5 to 18.5 s, the whole-game
test 12 to 15), well ahead of `internal/gameservice` (8 to 9) and
`internal/storage` (7.5 to 8). The rest of the run, about 5 s, is setting
up the databases, building the fixture and compiling.

**Setup repeats in each job.** Checkout, `setup-go`, `setup-node`, pnpm and
the caches take 25 to 40 s in each of five or six jobs. They run at once,
so the wall clock does not grow, but the minutes billed do.

## Next

**Integration tier.** A test AI player for `TestAIDueFollowsTheSeatToActThroughAGame` in
`internal/gameservice`, for determinism, not speed. It plays one person
against three AI players, for up to 2,000 moves, until it has seen every
kind of hand-over between them, and the person moving twice in a row needs
the AI players to win a bid or a trick. The agreed approach: a test AI
player with simple, known behaviour, kept in test code, and the game
service taking the players of AI moves as a dependency of its constructor,
passed to `ai.TakeTurnWith`; production passes none and plays every seat by
its labels. The list of personalities a host can choose is not changed. The
whole-game API test and the AI's own tests keep the real AI players. Find
the tests of this kind and propose the change before starting it. The
`advanceUntil` callers in that package wait for something a move or two
away and need no change.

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

## Open

- The release tests in parallel on CI: note the `release-test` job's
  times over the first few runs on `main`, against 365 s for the job and
  347 s for its `scripts/test e2e --release` step before. The deploy test
  should pace the step. Its first deploy builds five images while
  `TestReleaseBuildImagesPublic` builds its own, under limits set for a
  serial run (150 s for that deploy, 120 s for each step inside
  `deploy/deploy`). A time-out there in the first runs is that contention,
  not a regression: raise the first deploy's limit or keep the build test
  serial, as a decision to raise.
- The split of `checks`: note the times of `lint`, `backend-tests` and
  the gate over the first few runs once both Go caches are warm on `main`,
  against the 185 s before it. The first run of each new cache key
  compiles from cold.
- A Go cache that stays current. Each Go job's key hashes `go.mod` and
  `go.sum` alone, so a key is saved once and then restored unchanged
  while the code moves on, and each run compiles more of the app's own
  packages. A key naming the commit, with the job's prefix as a
  `restore-keys` fallback, would have every push to `main` save a fresh
  one. Its cost is cache storage (10 GB a repository, the oldest evicted
  first). Measure the split's warm times first, so the two gains are told
  apart.
- `staging` split in two, the deploy check and the browser part: worth it
  once `staging` is required.
- The `monitoring` job: about 6.5 minutes on its first run (19 December
  2026), 368 s of it `scripts/test e2e --monitoring`, which builds the
  images and starts staging before its tests, before Grafana joined it.
  It is no required check and
  nothing needs it, so it costs runner minutes, not time to merge. Locally
  the part took 320 s then, and with Grafana's tests 617 s, of which the
  Go tests took 578 s; its time limit is now 20 minutes and the job's 30.
  Grafana's two tests that take the site down and up again add about
  85 s. Before Grafana the Go tests' time was mostly
  waiting: `TestMonitoringLinesSurviveDownAndUp` 49 s,
  `TestMonitoringOnlyTheEnvironmentsStacksArrive` 37 s (a fixed 30 s wait
  to show that a stranger's line never arrives),
  `TestMonitoringSiteDeployReplacesNoMonitoringTask` 28 s,
  `TestMonitoringLogsThroughTheDeployer` 26 s,
  `TestMonitoringAutomaticDeployContainer` 25 s and
  `TestMonitoringUpDeploysTheStack` 21 s. The levers: shorter fixed waits,
  and tests sharing one `up` where each now brings monitoring up and down.
  Either changes the monitoring track's tests: a decision to raise.
- Whether the server should leave small answers uncompressed in production
  (`connect.WithCompressMinBytes`): a change of behaviour, so a decision to
  raise.
- A run's peak of test databases and connections. `scripts/databases`,
  `deploy/compose.dev.yaml` and `docs/worktrees.md` give about 45 and about
  sixty, measured while the batches ran one after another. With them at
  once, a 4-core cloud session peaked at about 20 and 32. On the
  development machine the peak may approach the sum of the two batches':
  measure it there, sampling `pg_database` and `pg_stat_activity` during a
  run, and correct the three figures. The cap of 150 and
  `max_connections=500` leave room for double.

## Ways to measure

- Timing a run by test: `scripts/test backend --integration --verbose --
  -json` prints `go test`'s events; those that end a test or a package
  carry its elapsed time. Without `--verbose` the script prints only its
  summary.
- Counting statements: set Postgres's `log_statement` to `all` for one run,
  then count the lines `docker logs` shows matching
  `LOG:  (execute [^:]*|statement):`. The driver logs `execute` with the
  statement's name before the colon. Reset the setting afterwards.
- **CI step times:** `gh api repos/{owner}/{repo}/actions/runs/<id>/jobs`
  gives each step's start and end. Documents-only runs skip every step,
  so filter them out (`scripts/build-images` near 0 s). For a step's
  log, use `gh api repos/{owner}/{repo}/actions/jobs/<job id>/logs`.
- **Four cores locally, like CI:** local pinned runs of `scripts/test e2e`
  fall within CI's range, so they are a fair guide to its e2e time, though
  not to its network or caches.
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
