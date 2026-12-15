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
  `--with-deps`: the runner image has its libraries. CI's figures are read
  from the merged pull request's run by the next design session.

## Where the time goes now

The full run, of about 19 seconds, is paced by `internal/api` (15 to 17),
nearly all of it the whole-game test (12 to 16 within a full run), which
keeps the real AI players. `internal/storage` follows at about 10. Some 3.5
seconds pass outside the Go tests (the databases, the build, the drop): not
examined. Work on other packages saves CPU but not time. At about 19
seconds the run may not be worth more work.

The slowest tests outside `internal/api`, all in `internal/storage`:
`TestMarkerMatchesEngineThroughAWholeGame` (about 6.5 seconds),
`TestMarkerWhenAHumanLeavesWhileDueAndTakesTheSeatBack` (about 6), then
`TestLoadRefusesAStartedGameWithAFreeSeat` (about 5.5) and
`TestLoadRefusesDamagedFinishedGame` (about 5). The last three were not
examined.

## Next

**E2E and CI time.** The browser tests on two workers, a unit with a
design session of its own, after the fault tests' silent-network follow-up
has merged. The measurements, the facts its design rests on and the
decisions it must settle are in `test-speed-e2e-findings.md`.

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

## Open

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
