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

What the integration run waits on is CPU, not the database. A CPU profile
of `TestAWholeGamePlayedThroughTheAPI`, the slowest test, showed the CPU
busy for 84% of the time: the race detector's own work at least a quarter
of it, garbage collection about 11%, loading games from storage about 9%.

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

The slowest test outside `internal/api` is now
`TestWaitOfAPlayerWhoWinsATrickAndLeadsNextKeepsItsInstant` in
`internal/storage`, at 24 to 35 seconds in a full run. It was not
examined.

Three candidates were examined and set aside:

- **Loading a game in one round trip.** Every read of a game is eleven
  round trips: a begin, nine queries in `storage.Load` and a commit. With
  the profile above, sending them together would trim perhaps 10 to 15%
  from the API's whole-game test and a millisecond or two from a request
  in production. sqlc cannot send different queries together, so the
  loader would need batching written by hand beside the generated code, a
  change to `sqlc.yaml` and a note in D-15. Parked: a modest gain for that
  cost.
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
