# Test speed

An open line of work, not placed in the order of work. Each open point is a
decision to raise before any work.

Timed on 2026-12-10: the front-end run takes about 6.5 seconds. The full
integration run takes about 81 seconds here: the run waits for its slowest
package, and that is
`internal/api`. Timed in a full run, `internal/api` took 49 seconds,
`internal/gameservice` 36, `internal/storage` 24 and `internal/auth` 4.
Measure the full run, not a package alone, before calling a change a gain.

What the integration run waits on is CPU, not the database. A CPU profile
of `TestAWholeGamePlayedThroughTheAPI`, the slowest test (about 21 seconds
alone, 30 beside the rest of its package), showed the CPU busy for 84% of
the time: the race detector's own work at least a quarter of it, garbage
collection about 11%, loading games from storage about 9%.

Two candidates were examined and set aside:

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


Open:

- **Where the race detector runs.** This is the largest lever left and
  nothing has been measured yet. The whole-game tests in
  `internal/gameservice` make one call after another from one goroutine,
  so the detector has little to find in them; the API's whole-game tests
  run a real server, where it has more. The option is to run some
  whole-game tests without it while every test of concurrency keeps it.
  That gives up coverage, so it needs a decision on evidence. Measure
  first: the full run by package and by test with the detector as now,
  the same with it off everywhere (the ceiling), and a list of the tests
  that would lose it with the goroutines each one starts. The detector is
  a flag of the build, so `scripts/test` would have to run a package
  twice, once with it and `-skip` and once without it and `-run`, or the
  tests would have to move to a package of their own. `scripts/test`
  already runs `internal/engine` without it, and `docs/testing.md` states
  that rule.
- Whether every whole-game test needs a game of its own.
  `TestAHumanAloneCanPlayAGameWithThreeAIPlayersToItsFinish` in
  `internal/api` is the second slowest test, at 11 to 17 seconds.
- In the front end, setting up jsdom is the largest cost left. Most test
  files show no sign of needing a page and could run in Vitest's `node`
  environment.
- Timing a run by test: `scripts/test backend --integration --verbose --
  -json` prints `go test`'s events; those that end a test or a package
  carry its elapsed time. Without `--verbose` the script prints only its
  summary. Times vary by several seconds between runs, so take more than
  one.
- Counting statements: set Postgres's `log_statement` to `all` for one
  run, then count the lines `docker logs` shows matching
  `LOG:  (execute [^:]*|statement):`. The driver logs `execute` with the
  statement's name before the colon. Reset the setting afterwards.
