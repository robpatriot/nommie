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
  `setup-go`'s one key is saved by whichever job ends first. Before the
  split, on 15 December 2026, `checks` took about 185 s: setup 35 to 45,
  `scripts/lint` 36 to 39, `scripts/test` 98 to 110.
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
  four cores, `scripts/test e2e --release` went from 234 s to 128 s in
  two runs, the Go tests from 195 s to 89 to 92. Beside the others, the
  image build test took 18 to 27 s, against 13 alone.

**CI's baseline**, before the browser tests went to two workers: the
`staging` job 302 to 338 s, its `scripts/test e2e` step 213 to 264 s,
`scripts/build-images` 42 to 56 s, `playwright install` 14 s at most; the
`checks` job 190 to 280 s. Locally, pinned to four cores, the browser part
took 1.3 to 1.7 min on two workers against 2.4 to 2.5 serially.

**On two workers**, the 17 full runs on CI that passed after the first
failure: the `scripts/test e2e` step 147 to 210 s (147 to 199 on `main`,
148 to 210 on pull requests), against 213 to 264 before. Of the first ten
full runs, one failed: the whole-game test waited for a header link that
had become a menu button, a cause unrelated to the workers, fixed in the
test.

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
up the databases, building the fixture and compiling. Before the fixture,
the tier played 35 whole games and took 23.7 to 25.1 s.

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

Reopening either is a decision to raise first.

- **Fewer requests in the API's whole-game test**, by reading the game
  after a move as the next seat: about 650 fewer requests, the package
  alone from about 40 seconds to 32 in a trial. Rejected: the mover would
  then not read its own move back in three moves out of four, and that a
  player sees the result of its own move at once is what the test is for.
- **The race detector off for some packages.** Off everywhere took the run,
  then serial, from 78 seconds to about 50. A real gain needs it off in the
  whole-game API test, which runs a real server and is where the detector
  has most to find. Set aside for that loss of coverage. For a trial,
  change which group a package falls in within `scripts/test`, and revert
  it afterwards.
- **More slots for parallel tests** (`-parallel 64`): every run of four
  failed, one holding 215 test databases against the cap of 150.
- **The whole-game test first in the source**, so it starts at once: it
  then took longer itself, and the run waits on the sum of the work, not on
  its order.
- **A start of its own for the whole-game test** needs a package of its own
  and the game helpers shared with it: not thought worth about a second.
- **`TestTheRowsAreExactlyTheStandInMoves` in fewer rounds.** It plays
  three seeds to round 14, its schedule of leaves and returns spread over
  rounds 1 to 13. Packed into fewer rounds, each absence is shorter, and
  the test needs a stand-in to win a bid while away: the seeds might then
  need choosing. Worth it only if `internal/storage` comes near pacing the
  run.
- **One deploy shared by the two deploy tests.**
  `TestDeployWithFailingMigrationLeavesBackends` already makes an ordinary
  deploy after its failed one, in the test itself, so it could absorb
  `TestDeployAgainWithNothingChanged` without tying two tests to an order.
  But a no-change deploy takes 6 to 7 s: merging would save about 5 s and
  turn two criteria into one test.
- **A cache of the Playwright browser:** 3 to 4 s at most, before the cost
  of restoring the cache. The install no longer runs `--with-deps`, which
  took most of the step.
- **Removing the whole-game browser test.** It runs beside the fault file,
  so removing it saves at most 12 s.
  - **What it alone covers:**
    - the two people's game streams held for the whole game through
      Caddy, on different backends, never reopened (asserted): a stream
      that lives through many silence-limit periods, which also tests
      cross-backend fan-out;
    - the page's state carried through 26 round transitions;
    - the 2-card rounds (12 to 15, only in the middle), where the bid
      control must mark the zero-bid limit and the dealer's bar;
    - both pages agreeing on the final scores.
  - **The proposed replacement.** A start test and a test from a
    near-end fixture would never reach the 2-card rounds: rounds 1–2
    and 25–26 all have 12 or 13 cards.
  - **The fixture is dear.** It is possible, since the tests already
    run `docker` (`web/e2e/backends.ts`) and could reach staging's
    Postgres. But the deal comes from `games.seed`, and every bid, trick
    and play is a row, so two rounds from the end means writing about
    160 legal plays for each player, matching the deal. That needs the
    engine.
  - **If it is ever the critical path,** the option to design instead:
    rounds 1–2 and 25–26 in the pages, the middle rounds through the API
    (Connect calls with each person's session cookie), with the pages
    left open. Its 78 s is mostly browser work: about 210 moves for each
    person, at about 0.37 s each.

## Open

- The release tests in parallel on CI: note the `release-test` job's
  times over the first few runs on `main`, against 365 s for the job and
  347 s for its `scripts/test e2e --release` step before. The deploy test
  should pace the step. Its first deploy builds four images while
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
- **A changed deploy without a rebuild:** `docker tag` the three images
  under a new tag and deploy that tag. Remove the tags afterwards.
- **Cold builds:** `--no-cache` gives each build an empty cache mount of
  its own, so it cannot time builds that share a cache. Time those
  without it: give the mounts fresh ids, the same in every Dockerfile
  that shares them, and change an `ENV` line after the first `FROM` so
  that the steps run again.
- **Machine state:** stale BuildKit cache mounts hold only disk space;
  `docker builder prune` clears them, along with the rest of the build
  cache.

## Learned the hard way

- A property test that requires every kind of hand-over between a person
  and the AI players cannot stop after one round. A person moving twice in
  a row needs them to win a bid or a trick, and in one seed of ten no round
  did; such a test plays on until it has seen each case.
- A test that plays random moves until a case arises is fragile rather
  than flaky: the seed is fixed, but nobody chose when the case comes, and
  a change to dealing or to the AI can make it come later or not at all.
  The old trick-winner test's check was hollow for that reason: its counter
  also counted the last bidder choosing trump, so it passed without the
  trick case.
- A hand-written file cannot live in `internal/storage/db`, because
  `scripts/generate` empties that folder.
- `sqlc` rejects an unqualified column in a subquery on a table that shares
  the column's name with the outer one ("column reference is ambiguous"),
  so those queries name each column's table.
- A subquery that finds the round from the outer row's game id, not from
  the parameter, runs for every row: it cost the whole-game test 2 seconds
  until it was given the parameter.
- Connect keeps gzip writers in a pool and the game tests were not reusing
  them; whether that is the race detector's doing (it makes a pool drop
  items) or also happens in a normal build was not checked.
- A fault planted in `storage.Save` or `storage.Load` that the fixture game
  shows stops the run at the fixture's build, before any test. To see which
  tests catch it, spare the fixture: it is game 1 in the template.
