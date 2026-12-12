# The simulator, step 2: a run on every core

## Goal

A run of the simulator plays its games one after another on one core. This
unit plays them on several workers at once, by default one for each core,
so that a run of thousands of games takes a fraction of the time.

The number of workers must not be able to change a result. The record of a
run is byte for byte the same whatever the number of workers, and so is its
summary. That rule is what lets every later step (the report, two runs
compared, replay of one game) trust a record made in parallel.

This is step 2 of the build order in section 12 of
`docs/rewrite/simulator-design.md`. Sections 4 and 6 of that document state
the rule and the tests. `docs/simulator.md` describes what step 1 built.

## Acceptance criteria

"Record" means every byte written to the writer given to `simulator.Run`.

Through the public interface of `internal/simulator`:

1. `simulator.Run(ctx, h, w, workers)` with the same header gives a
   byte-identical record and an equal `Summary` (compared with
   `reflect.DeepEqual`) for `workers` of 1, 2, 3, 8 and a number larger
   than `h.Games`. Shown for at least two line-ups: four different players
   that include the rule player with and without changed settings
   (24 seatings, 24 games), and `rule random random random` (4 seatings,
   at least 8 games).
2. `Run` with `workers` of 0 or a negative number returns an error and
   writes nothing, not even the header.
3. `Run` with a context that is already done writes the header line only
   and returns an error that wraps the context's error, for `workers` of 1
   and of 8. This holds on every run of the test, not most of them.
4. Every game line of a record made with 8 workers equals the JSON encoding
   of `simulator.Play(h, n)` for its number `n`, and the lines are in the
   order of their numbers from 0 with none missing.
5. `TestPinnedRecord` in `internal/simulator/simulator_test.go` makes its
   record with 4 workers and passes with its pinned hash unchanged.

Inside the package, with a stand-in for the function that plays a game (see
"The seam for tests" under Decisions). No test sleeps or reads a clock;
order is forced with channels. Unless a criterion says otherwise, a
stand-in returns at once a made-up `Game` that differs for each number
(it plays no real game, so these tests are cheap), and "a full record" is
the header line followed by the JSON encoding of those made-up games in
order, which the test builds itself.

6. **Games that finish out of order are written in order.** With 4 workers
   and a stand-in whose game 0 does not return until games 1, 2 and 3 have
   returned, the record is a full record.
7. **The games held back are bounded.** With 2 workers, a header of four
   random players with `2 * window` games, and a stand-in whose
   game 0 does not return until released, the stand-in is never called for
   a game numbered `window` or above while game 0 is unwritten, where
   `window` is the package's constant. The test waits until game
   `window - 1` has been asked for, checks that no higher number has been,
   releases game 0, and the run then ends with a full record.
8. **A failed game ends the run with a clean record.** With 4 workers, a
   run of 40 games and a stand-in that returns an error for game 10 (and
   for game 12, with a different error), `Run` returns game 10's error
   (`errors.Is`), and the record is the header and the lines of games 0
   to 9, each equal to the same line of a full record. No line for game 11
   or later is written, although some of those games were played.
9. **A stop during the run keeps every game begun.** With 4 workers, a run
   of 40 games and a stand-in whose game 10 cancels the context before it
   returns and whose games 11 and above do not return until the context is
   done, `Run` returns an error that wraps `context.Canceled`, and the
   record is the header and the lines of games 0 to `m - 1` in order, for
   some `m` from 11 to 15, each equal to the same line of a full record.
   The stand-in is called for no game numbered `m` or above, and by the
   time `Run` returns every call of the stand-in has returned. The range
   is what the design allows: when game 10 cancels, the three other
   workers may each hold a later game, and one more may already have been
   offered by the dispatcher after its check of the context.
10. **A failed write ends the run.** With 4 workers, a run of 40 games and
    a writer that fails on its third write (the header is the first), `Run` returns an error that wraps the
    writer's error, and by the time `Run` returns every call of the
    stand-in has returned.
11. `Run` leaves no goroutine behind in any of cases 6 to 10. Shown by
    running each case inside `synctest.Test` (`testing/synctest`), which
    fails a test whose goroutines are still blocked when it ends.

Through `run` in `cmd/simulator` (package `main`, so these tests are the
implementation session's):

12. `-workers 1` and `-workers 4` with the same seed, games and players
    give identical standard output.
13. `-workers 0`, `-workers -1` and `-workers x` return an error and write
    nothing to standard output.
14. The last line of standard error names the number of workers used: the
    smaller of the number asked for and the games of the header (the
    number after rounding up to whole seating cycles). Without `-workers`
    the number asked for is `runtime.GOMAXPROCS(0)`. Shown without the
    flag, with `-workers 1` (the line reads `1 worker`) and with a number
    larger than the games.

Named checks, run by hand and reported with the work:

15. `just simulate -games 2400 -seed 1 -workers 1 rule rule rule rule` and
    the same without `-workers`, each redirected to a file outside the
    checkout, give files with the same `sha256sum`. The elapsed time of
    each, and the number of cores, go into `docs/setup/simulator-stream.md`.
    On a machine with 4 or more cores the second is expected to take less
    than half the time of the first; if it does not, stop and report before
    going on.
16. `scripts/test backend -- -count=20 ./internal/simulator ./cmd/simulator`
    passes: the tests above are repeated under the race detector, since a
    fault in ordering may show on one run in many.

## Decisions

None of these is marked ADR. Each is contained in one package and cheap to
change, and the reason for each is stated in `docs/simulator.md` or in a
comment.

**`Run` takes the number of workers as an argument.** The signature becomes
`Run(ctx context.Context, h Header, w io.Writer, workers int) (Summary, error)`.
Fewer than 1 is an error, returned before anything is written. More workers
than games is allowed and uses one worker for each game. `Run` does not
choose a default: the program does, since only it knows the machine.
- Rejected: a field of `Header`. The header is what decides a game, and the
  number of workers must not; a record would also differ between machines.
- Rejected: a second function beside a serial `Run`. Two paths could drift
  apart. One worker is the serial run, through the same code.

**The number of workers is not in the record.** It appears only on standard
error. Two records of one run made with different numbers of workers must
be the same bytes.

**`-workers N` on the command line, one for each core by default.** The
default is `runtime.GOMAXPROCS(0)`, which is the number of cores the
process may use, lower than the machine's count inside a container with a
processor limit. The flag's default value is that number, so `-h` shows it.
A value below 1 is an error.
- Rejected: `runtime.NumCPU()`, which ignores a container's limit and would
  start more workers than can run.
- Rejected: 0 to mean "every core". One meaning for each value is plainer.

**Workers share nothing and decide nothing.** A worker is given a game's
number, calls `Play(h, number)` and hands back the `Game` or the error.
`Play` already builds its players afresh for each game from the header, so
no player, generator or state is shared between workers. Only the goroutine
that called `Run` writes to the writer and adds to the `Summary`, and it
does both in the order of the games' numbers. The summary's share of wins
is a sum of fractions, which depends on the order of adding; adding in the
order of the numbers makes it the same as a serial run's.
- Rejected: each worker keeping totals that are merged at the end. The
  merged sum of fractions could differ in its last digit with the number of
  workers.

**Games are handed out in order and written in order, with a bounded
number held back.** The suggested shape, which the criteria above fix where
it matters:
- A dispatcher goroutine hands out the numbers 0, 1, 2 and so on, one at a
  time, to whichever worker is free, over an unbuffered channel.
- Workers send each finished game to the goroutine that called `Run`.
- That goroutine keeps the games that arrive early in a map by number, and
  whenever it holds the next number due, writes it, adds it to the summary
  and moves on.
- A game is handed out only while its number is below the next number due
  plus `window`, an unexported constant of 1024. A buffered channel of
  `window` tokens does this: the dispatcher takes one before handing out a
  game, and the writer returns one for each game written. A held `Game` is
  about 100 bytes, so at most about 100 kB is held.
- Why a bound: if writing is slower than playing (a pipe that is read
  slowly), or one game is far slower than the rest, the games held would
  otherwise grow without limit. The bound cannot deadlock: the next game
  due is always handed out before any later one, so it finishes and frees
  a token.
- Rejected: a slice of every game of the run, written at the end. It keeps
  nothing of a long run that is interrupted or fails.
- Rejected: writing in the order games finish and sorting later. The record
  would differ from run to run, and a record cut short would have holes.
- Rejected: an added library for the worker pool. Channels and
  `sync.WaitGroup` are enough, and a dependency needs a reason.

**Stopping.** Three things stop a run early: the context is done, a game
returns an error, or a write fails. In each case:
- No further game is handed out. The dispatcher checks `ctx.Err()` before
  each game, as a test of its own and not as one case of a `select`: a
  `select` with two ready cases picks one at random, and a run whose
  context was done at the start could then play a game.
- Every game already handed out is played to its end. A game cannot be
  interrupted part-way, and `Run` returns only when every worker has
  finished, so no goroutine outlives it.
- When the context is done, every game that was handed out is written, in
  order. Games are handed out in order, so these are games 0 to `m - 1`
  with no gap, and nothing played is thrown away. The error is, as now,
  `stopped before game m of N` wrapping the context's error.
- When games fail, the lines before the lowest-numbered failed game are
  written and that game's error is returned. Games after it that were
  played are dropped: a record never has a gap. Taking the lowest number
  makes the error the same on every run. If the context is also done, the
  game's error is the one returned.
- When a write fails, nothing more is written and the write's error is
  returned, as now.
- The cost: an interrupt is answered once the games in play have finished.
  That is milliseconds today. For the sampling player it may be up to 40
  seconds; that is accepted, since the serial run already waits for the
  game in play.
- Rejected: abandoning games in play on an interrupt. It needs a context
  threaded through every decision of every player, to save a wait that is
  short for every player that exists.

**A worker does not recover from a panic.** The Go conventions ask every
background task to recover and log. A worker is not one: it is owned and
waited for by `Run`, in a command-line program, where a panic that ends the
program with its stack is the right outcome, as it is in the serial run. A
player's panic never reaches a worker: `ai.TakeTurnWith` already turns it
into a fault. What is left is a bug in the engine or the simulator.
- Rejected: turning a panic into that game's error. It would hide the stack
  and write a clean-looking record up to a bug.

**The seam for tests.** `Run` checks `workers` and calls an unexported
`run(ctx, h, w, workers, play)`, where `play` is a
`func(Header, int) (Game, error)` and `Run` passes `Play`. Criteria 6 to 11
need a game that blocks, fails or cancels on demand, and nothing reachable
through the header can do that without a sleep. The check of the header and
the writing of it stay in the path every caller takes.
- Rejected: a test-only kind of player. It would have to be nameable in a
  header, so it would exist in the program.

**The summary line names the workers.** The last line of standard error
becomes, for example,
`seed 1; 4 seatings in turn; 8 workers; 1.9s, 0.8 ms a game`, with
`1 worker` for one. The number is the workers used, which is fewer than
the number asked for when the run has fewer games; `cmd/simulator` works it
out as the smaller of the two, and `Run` returns nothing new. The time is
time on the clock, and "ms a game" is that time divided by the games, so it
falls as workers are added. Time for each decision belongs to step 3.

**The pinned record stays as it is.** `TestPinnedRecord` was written in
step 1 and already pins the record of a small run by its hash. This unit
adds no second pin; it makes that test use 4 workers, so that CI checks at
once that the result is the same on another machine and with workers.

## Affected

Changes:

- `internal/simulator/run.go`: `Run` gains `workers`; the unexported `run`,
  the workers, the ordered writing, `window`. Doc comments on `Run` say
  what a stop leaves in the record.
- `cmd/simulator/main.go`: the `-workers` flag, its check, the usage line,
  the call of `Run`, the last line of the summary, and the comment in
  `main` on what an interrupt does.
- `internal/simulator/simulator_test.go`: the helper `record` gains a
  `workers` argument and its callers pass one. These existing tests are
  named so that the test engineer may change them: `record`,
  `TestRunIsDeterministic`, `TestRunSeedChangesGames`, `TestRecord`,
  `TestPinnedRecord` (4 workers), and any other caller of `record` or of
  `simulator.Run` in that file. Existing callers other than
  `TestPinnedRecord` pass 1.
- `internal/simulator/header_test.go`: `TestRunWithACancelledContext` is
  named for the same reason; it becomes criterion 3.
  `TestBadHeadersAreRefused` also calls `simulator.Run` and passes 1.
- `internal/simulator/internal_test.go` or a new file beside it: the tests
  of criteria 6 to 11.
- New tests of criteria 1, 2 and 4 in package `simulator_test`.
- `cmd/simulator/main_test.go`: criteria 12 to 14, and the existing tests
  that read the last line of standard error.
- `docs/simulator.md`: `-workers` under "Running it"; under "What decides a
  game", that the number of workers reaches no result and why (workers
  share nothing, one goroutine writes in order); under "The record", what
  an interrupt, a failed game and a failed write leave; under "The
  summary", the new last line.
- `docs/rewrite/simulator-design.md`: the status line says steps 1 and 2
  are built. Section 4 says "totals are whole-number sums"; correct it to
  what is built: the share of wins is a sum of fractions, added in the
  order of the games. Section 6 says workers take game numbers "from a
  shared counter"; correct it to games handed out in order with a bounded
  number held back.
- `docs/setup/simulator-stream.md`: step 2 done, step 3 next, the times
  measured in check 15, and anything learned the hard way.
- `docs/setup/handover-to-claude-code.md`: the simulator's status line
  only.
- `justfile`: the comment above `simulate`, only if its example should
  show `-workers`; the recipe itself does not change.

Must not change:

- The format of the record, the constant `Format`, the header's fields and
  the bytes of any record. The pinned hash in `TestPinnedRecord` stays
  `0f5fbbfb8b854ee2b5b82c2eb2e7b11f84beee5a5261bbfa7ea13c9a74b41341`.
- `Play`, `play`, `gameSeed`, seating, `Summary`, `Standing` and
  `Summary.Print`.
- `internal/ai` and `internal/engine`. If the race detector reports shared
  state in either, stop and raise it; do not fix it in this unit.
- `go.mod`: no new dependency.
- D-31 in `docs/rewrite/decisions.md`: nothing here contradicts it.

## Open questions

None. One point is left out on purpose and is not to be settled in this
unit: after a first interrupt the program waits for the games in play, and
a second interrupt does nothing more. If the wait becomes long with the
sampling player, a second interrupt that exits at once can be added then.

## Tasks

- [ ] Read `docs/simulator.md`, sections 4 and 6 of
      `docs/rewrite/simulator-design.md`, and `internal/simulator/run.go`.
- [ ] Change `Run` to take `workers`, add `run` with the `play` argument,
      the workers, the ordered writing and `window`, with the stopping
      rules above.
- [ ] Add `-workers` to `cmd/simulator/main.go`, pass it to `Run`, and
      name the workers in the last line of the summary.
- [ ] Make the existing tests compile: `record` and its callers, and the
      callers of `simulator.Run`.
- [ ] Have the test engineer write the tests of criteria 1 to 5, naming to
      it the existing tests listed under Affected.
- [ ] Write the tests of criteria 6 to 11 inside the package and of 12 to
      14 in `cmd/simulator`.
- [ ] Plant faults one at a time and confirm a test catches each: write
      games as they arrive and not in order; add to the summary as games
      arrive; drop the bound on games held; return the first error to
      arrive and not the lowest-numbered; put the context check inside the
      `select`; return from `Run` before the workers finish.
- [ ] Run checks 15 and 16 and record the times.
- [ ] Update the documents listed under Affected.
- [ ] Run `scripts/generate` twice and confirm the second changes nothing,
      then `scripts/test backend --integration` and `scripts/vuln`.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch, and fix what it finds.

## Notes
