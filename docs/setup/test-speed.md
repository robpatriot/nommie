# Test speed

An open line of work, not placed in the order of work. Each open point is a
decision to raise before any work.

Timed on 2026-12-10, in a cloud session with 4 cores: the front-end run
takes about 6.5 seconds, the full integration run 65 to 68. Times vary by
several seconds between runs, so take more than one, and discard the first
after a change of flags: it compiles.

How the integration run is shaped: `scripts/test` splits the packages into
up to four `go test` commands, with and without the race detector, and with
and without the property library's flags. The commands run at once. Before
they did, they ran one after another and the run took about 78 seconds:
the packages with the property library (`internal/storage`, 28 seconds)
then the rest (`internal/api`, 45). Run at once, the two batches take CPU
from each other (`internal/api` takes about 60 seconds, `internal/storage`
about 50), so the gain is the idle time in each batch's tail, not the
shorter batch whole. Measure the full run, not a package alone, before
calling a change a gain.

What the integration run waits on depends on the machine. In the 4-core
cloud session it was CPU, not the database: a CPU profile of
`TestAWholeGamePlayedThroughTheAPI`, the slowest test, showed the CPU
busy for 84% of the time: the race detector's own work at least a quarter
of it, garbage collection about 11%, loading games from storage about 9%.
On the development machine (16 cores) the same test, run alone, waits as
much as it works: of about 19 seconds, about 7 were spent waiting for
Postgres to answer (some 3,000 requests made one after another, each
about a dozen round trips), and the CPU was busy 61% of the time. An
execution trace shows the waits (`-trace`, then
`go tool trace -pprof=net`); a CPU profile alone does not.

**Fewer whole games (done).** Nine integration tests played all 26
rounds; one still does, `TestAWholeGamePlayedThroughTheAPI`. The rest
take the game where they need it with `storagetest.Advance`
(`internal/storage/storagetest`): it stores the engine's first legal move
for whoever is to act, one change at a time in one transaction, with no
service and no AI choosing, about 1.5 seconds for a whole game. A test
that needs a finished game gets one that way; a test of the finish plays
round 26 alone; a test of a property of every move plays through the
service from the start until it has seen each case it requires, then
skips to round 26 and plays it out. Two full runs each, before and after,
with the batches run at once: the run from 59 to 63 seconds to 50 to 52,
`internal/api` from 55 to 59 to about 47, `internal/gameservice` from 46
to 50 to about 20, `internal/storage` from 46 to 49 to 38 to 40 (it
shares the CPU with the others, so it gains too). `internal/api` still
sets the pace, and its whole-game test is now well over half of it.
Learned the hard way: a property test that requires every kind of
hand-over between a person and the AI players cannot stop after one
round. A person moving twice in a row needs them to win a bid or a
trick, and in one seed of ten no round did; such a test plays on until
it has seen each case.

**Tests that set up their cases (started).** A test that plays random
moves until a case happens to arise is slow, and fragile rather than
flaky: the seed is fixed, so it plays the same game every run, but nobody
chose when the case comes, and a change to dealing or to the AI can make
it come later or not at all. Such a test now chooses its moves so that the
case arises at a known point, and fails at once if it does not.

- Done: `TestWaitOfAPlayerWhoWinsATrickAndLeadsNextKeepsItsInstant` in
  `internal/storage`. It played three whole random games; it now plays one
  game with chosen moves (`lastToActWins`): the dealer, who bids last, bids
  1 after three bids of 0, and the last player of a trick plays a card that
  takes it whenever one can. Both cases arise in the first trick, and the
  test fails if round 1 ends without them. On the development machine (16
  cores) the test went from about 15 seconds to 0.1, `internal/storage`
  from about 18 to 13.5, and the full run stayed at about 29:
  `internal/api` sets its pace there, at about 27.5. Learned on the way:
  the old test's check that a trick winner led the next trick was hollow.
  Its counter of continued waits also counts the last bidder choosing
  trump, so it passed without the trick case; `run` now counts the trick
  case on its own (`led`).
- Next: tests through the game service or the API that play on until a
  case arises and need the AI players to cooperate. A survey found one:
  `TestAIDueFollowsTheSeatToActThroughAGame` in `internal/gameservice`,
  which plays one person against three AI players, for up to 2,000 moves,
  until it has seen every kind of hand-over between them; the person
  moving twice in a row needs them to win a bid or a trick. The
  `advanceUntil` callers in that package wait for something a move or two
  away and need no change. This step is for determinism, not speed: the
  package does not set the pace of the run. The
  agreed approach: a test AI player with simple, known behaviour, kept in
  test code, and the game service taking the players of AI moves as a
  dependency of its constructor, passed to `ai.TakeTurnWith`; production
  passes none and plays every seat by its labels. The list of
  personalities a host can choose is not changed. The whole-game API test
  and the AI's own tests keep the real AI players. Find the tests of this
  kind and propose the change before starting it.

**One whole game in the marker test (done).**
`TestMarkerMatchesEngineThroughAWholeGame` in `internal/storage` checks
the waiting marker after every saved change of a whole game. It played two
fixed games; it now plays one, which still has waits that continue across
a move. On the development machine the test went from about 10.5 seconds
to 6.6, `internal/storage` from about 13.5 to 11.5, and the full run
stayed at about 29.

**No compressed answers in the game tests (done).** The server compresses
every answer with gzip, whatever its size: Connect's default, which no
code changes. In the whole-game test nearly 90% of the memory allocated
(1.7 of 1.9 GB) was gzip writers, and the race detector's bookkeeping for
that memory about 2.5 seconds of CPU. Connect keeps the writers in a pool
and they were not being reused; whether that is the race detector's doing
(it makes a pool drop items) or also happens in a normal build was not
checked. The client of `newGameEnv` now asks for no compression, and
`TestACompressedAnswerReadsTheSame` reads one compressed answer with a
default client. On the development machine the whole-game test alone went
from about 19 seconds to about 15, and the full run from 28.9 to between
25.4 and 26.6 (three runs). The clients the other tests of `internal/api`
build for themselves (the streams, the AI turns, the announcements) still
accept gzip. Not examined: which test paces the run now, and whether the
server should leave small answers uncompressed in production
(`connect.WithCompressMinBytes`), which is a change of behaviour and a
decision to raise.

**A game loaded in one round trip (done).** Every read of a game was
up to ten round trips: a begin, up to eight queries and a commit. The loader now
sends its queries as one batch (`internal/storage/fetch.go`), so a read
is three. The batch is written by hand with the query text and row types
`sqlc` generates, which `emit_exported_queries` in `sqlc.yaml` makes
visible to `internal/storage`; the tricks, plays and final-trick queries
find their round for themselves. On the development machine the
whole-game API test alone went from about 15 seconds to about 10, and the
full run from between 25.4 and 26.6 seconds to between 19.4 and 21.6
(four runs). Learned on the
way: a hand-written file cannot live in `internal/storage/db`, because
`scripts/generate` empties that folder. `sqlc` rejects an unqualified
column in a subquery on a table that shares the column's name with the
outer one ("column reference is ambiguous"), so those queries name each
column's table. And a subquery that finds the round from the outer row's
game id, not from the parameter, is run for every row: it cost the
whole-game test 2 of its seconds until it was given the parameter.

**The tests of the API parallel, but one (done).** Go runs a package's tests that
are not marked parallel first, one at a time, and every parallel test
waits for the last of them. In `internal/api` 23 of 103 tests were not
marked (the deadlines, the logging of failures, `GetMe`, the limits on
calls), and the whole-game test started about 5 seconds into the package.
Each builds its own database, server and log, so 22 are now marked. The
one left, `TestACallThatCannotReachTheDatabaseIsUnavailable`, gives up a
port and needs it to stay free, and takes about 0.3 seconds. On
the development machine the full run went from about 22 seconds to between
17.9 and 20.6 (four runs), about 2.5 seconds, not 5: the whole-game test
shares the CPU with more tests and takes up to 3 seconds longer, and it
now waits its turn for one of the slots Go gives parallel tests, as many
as the machine has cores, for anything up to 5 seconds. Two ways round
that wait were tried and dropped:

- More slots (`-parallel 64`): every run of four failed. One held 215 test
  databases against the cap of 150, and those that got further were no
  faster.
- The whole-game test first in the source, in a file that sorts before the
  others: it started at once in three runs of six, since the parallel
  tests are all released together and race for the slots. When it did
  start at once it took 15.3 to 15.8 seconds, not 12, and the package
  ended about a second sooner. The run waits on the sum of the work now,
  not on its order.

The slowest tests outside `internal/api` are now, on the development
machine, `TestMarkerMatchesEngineThroughAWholeGame` (about 6.5 seconds)
and `TestMarkerWhenAHumanLeavesWhileDueAndTakesTheSeatBack` (about 6),
then `TestLoadRefusesAStartedGameWithAFreeSeat` (about 5.5) and
`TestLoadRefusesDamagedFinishedGame` (about 5), all in `internal/storage`.
The last three were not examined.

**Where the run's time goes now.** On the development machine the full
run, of about 19 seconds, is still paced by `internal/api` (15 to 17
seconds), nearly all of it `TestAWholeGamePlayedThroughTheAPI` (12 to 16
within a full run), which keeps the real AI players. `internal/storage`
follows at about 10. Some 3.5 seconds pass outside the Go tests, before
the first package starts and after the last ends (the databases, the
build, the drop): not examined. Work on other packages saves CPU but not
time. A further cut in the run needs the whole-game test faster, and its
levers below were each rejected or set aside: reopening one is a decision
to raise first. A start of its own for that test needs a package of its
own, so that it runs as a separate process, and the game helpers shared
with it: not thought worth about a second. At about 19 seconds the run may
not be worth more work.

Two candidates were examined and set aside:

- **Fewer requests in the API's whole-game test.** It makes about 3,000
  requests for some 900 moves: the player to act reads its own view,
  moves, and reads the game again; about 380 more read the game as every
  player and a spectator. Making the read after a move as the next seat
  would drop about 650 requests and took the package alone from about 40
  seconds to about 32 in a trial. Rejected: the mover would then not read
  its own move back in three moves out of four, and that a player sees
  the result of its own move at once is what the test is for.
- **Running some tests without the race detector.** Measured with the
  batches still run one after another: the detector off everywhere took
  the run from 78 seconds to about 50, the most this lever could give. Off
  everywhere but `internal/api`, the run took 82: that package alone with
  the detector takes about 40 seconds, and the rest then ran after it. A
  real gain needs the detector off in `internal/api`'s whole-game test,
  which runs a real server and is where the detector has most to find.
  Set aside for that loss of coverage. For a trial, change which group a
  package falls in within `scripts/test`, and revert it afterwards.

Open:

- In the front end, setting up jsdom is the largest cost left. Most test
  files show no sign of needing a page and could run in Vitest's `node`
  environment.
- A run's peak of test databases and connections. `scripts/databases`,
  `deploy/compose.dev.yaml` and `docs/worktrees.md` give about 45 and
  about sixty, measured on the development machine while the batches ran
  one after another. With them at once, a 4-core cloud session peaked at
  about 20 and 32. On the development machine the peak may approach the
  sum of the two batches': measure it there, sampling `pg_database` and
  `pg_stat_activity` during a run, and correct the three figures. The cap
  of 150 and `max_connections=500` leave room for double.
- Timing a run by test: `scripts/test backend --integration --verbose --
  -json` prints `go test`'s events; those that end a test or a package
  carry its elapsed time. Without `--verbose` the script prints only its
  summary.
- Counting statements: set Postgres's `log_statement` to `all` for one
  run, then count the lines `docker logs` shows matching
  `LOG:  (execute [^:]*|statement):`. The driver logs `execute` with the
  statement's name before the colon. Reset the setting afterwards.
