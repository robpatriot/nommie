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

## Done

- **Fewer whole games.** Only `TestAWholeGamePlayedThroughTheAPI` plays all
  26 rounds. The rest take the game where they need it with
  `storagetest.Advance`, which stores the engine's first legal move for
  whoever is to act.
- **A test that sets up its case** instead of playing random moves until it
  arises: `TestWaitOfAPlayerWhoWinsATrickAndLeadsNextKeepsItsInstant`
  chooses its moves (`lastToActWins`) and fails at once if round 1 ends
  without its cases.
- **One whole game in the marker test**
  (`TestMarkerMatchesEngineThroughAWholeGame`).
- **No compressed answers in the game tests.** The client of `newGameEnv`
  asks for none; `TestACompressedAnswerReadsTheSame` reads one compressed
  answer with a default client. Gzip writers had been nearly 90% of the
  whole-game test's allocations.
- **A game loaded in one round trip**: the loader sends its queries as one
  batch (`internal/storage/fetch.go`).
- **The tests of the API parallel, but one**:
  `TestACallThatCannotReachTheDatabaseIsUnavailable` gives up a port and
  needs it to stay free.
- **Front-end tests under `node`**, with jsdom only where a test needs a
  page.
- **The deploy script waits for convergence itself**: it sends the main
  stack detached and polls Swarm, where `docker stack deploy
  --detach=false` waited five seconds on every unchanged service. A deploy
  with nothing changed went from about 22 s to 6 to 7 s locally; a backend
  that crashes after starting fails the deploy in about 9 s. The deploy
  tests gained a broken-`Caddyfile` case. CI's `scripts/test e2e` step
  was 236 to 292 s before.
- **Faster image builds and a lighter Playwright install.**
  `scripts/build-images` builds the three images at once with
  `docker buildx bake` (`deploy/images.hcl`). The Go Dockerfiles no longer
  run `go mod download`, which fetched the development tools' modules too
  (954 MB against the images' 67 MB), and share cache mounts of modules and
  compiled packages. All three images from empty caches, on four cores:
  53 to 60 s before, 21 to 24 s after. CI installs the browser without
  `--with-deps`: the runner image has its libraries. CI's `staging` job,
  read from GitHub on 2026-12-15:

  | Step | Before the deploy wait | After it | After the image builds too |
  |---|---|---|---|
  | `playwright install` | 15–39 s | 16–44 s | 14 s at most |
  | `scripts/build-images` | 60–89 s | 60–100 s | 42–56 s |
  | `scripts/test e2e` | 236–292 s | 213–264 s | 216–251 s |
  | The whole job | about 7 min | 332–422 s | 302–338 s |

  The middle column is 7 runs and the last 3. The image builds do not touch
  `scripts/test e2e`, so its last two figures are one range, 213 to 264 s.
  The `checks` job took 190 to 280 s over the first nine of those ten runs.
- **The browser tests on two workers.** `web/e2e/playwright.config.ts`
  sets `workers: 2`, so the whole-game file and the fault file run at once;
  `fullyParallel` stays off, so each file's tests run in order on one
  worker, and `retries` stays 0. The whole-game test may move the guest's
  game stream up to 20 times (`MOVES`, from 8): with the fault tests'
  connections in between, where a move lands is close to chance. Five
  runs pinned to four cores: the browser part took 1.3 min four times and
  1.7 once, against 2.4 to 2.5 serially; the whole game 1.3 to 1.7 min,
  the fault tests about 36, 8 and 29 s. The sign-in limit was left alone:
  both files and the staging check fit within it, with room for one more
  person (`docs/testing.md`, "End to end").

- **The simulator's tests only when named** (`docs/testing.md`, "Go"):
  the unit tier went from about 19 s to 6 locally.

## Where the time goes now

Locally: unit about 6 s, integration 27, front end 11, e2e 153, the first
three one after another. On CI, `checks` (209 to 308 s) and `staging`
(216 to 293) are about level, but `staging` is not a required check, so
merges wait on `checks` alone.

Integration is paced by `internal/api` (22.6 s, the whole-game test
17.2), then `internal/storage` (16.7, of which `TestFinishedGamesOfAUser`,
four whole games, 13.3). The tier plays about 30 whole games, one through
the API; about 15 tests need only a finished game to exist. Each game is
about 866 saves, and a game stored late still needs every earlier row.

In e2e, the deploy check takes 40 s, `TestDeployWithBrokenCaddyfileFails`
23 of it, not examined; the browser part 84 s.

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

- The first ten full CI runs after the browser tests went to two workers,
  on any branch, are to be looked at (list them as "CI step times", under
  "Ways to measure", says). If a browser test fails in any of them and the
  cause is not shown to be something else, set `workers: 1` again in
  `web/e2e/playwright.config.ts` while the cause is found. Note the
  `scripts/test e2e` step's times beside the figures under "Done". Six
  have passed so far, at 139 to 206 s.
- One whole game in the integration tier, the API's, unless another has a
  clear reason. Proposed: a finished game made once per run in the test
  database template, copied by a helper in a few SQL statements.
- `checks` split into parallel jobs. To settle: the Go cache key the jobs
  share, the required check's name, the documents-only skip.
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
- **Machine state:** the experiments of 2026-12-15 left BuildKit cache
  mounts that no build uses. They hold only disk space;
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
