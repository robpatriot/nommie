# The simulator's report: margins of error, neighbours, decision times and the control checks

Step 3 of the simulator's build order (`docs/rewrite/simulator-design.md`,
section 12). Read that design, `docs/simulator.md` and
`docs/setup/simulator-stream.md` before starting.

## Goal

A run of the simulator ends today with a summary of mean scores and shares
of wins, with nothing to say whether a difference between two players is
real. This unit replaces the summary with a report that gives, for each pair
of different players, the difference in score and in share of wins with a
95% margin of error, and each player's results by who sat beside it. It
adds the time each player takes for a decision, shown on the console only,
and a command that runs the two control checks which show the margins can be
trusted. To make the first of those checks possible, one configuration can
be seated under two labels as two different players.

Reading a record back from a file, comparing two runs and the table of bids
against tricks are later steps and are not built here.

## Acceptance criteria

Seats are numbered clockwise. For a seat `s`, **left** is seat `s+1`,
**opposite** is `s+2` and **right** is `s+3`, all modulo 4
(`engine.Seat.Next` is "left").

### Labels

1. `ParsePlayer("a=rule")` returns a player of kind `rule` with the default
   settings, `Label` `"a"` and `Name` `"a=rule"`.
   `ParsePlayer("b=rule:RuffVoid=0.5")` returns label `"b"` with that one
   setting changed. `ParsePlayer("x=random")` returns a random player
   labelled `"x"`. A spec with no label parses exactly as it does today,
   with an empty `Label`.
2. A label is one or more ASCII letters and digits. `=rule`, `a b=rule`,
   `a-b=rule` and `a=` are errors. In `rule:ReadBids=false` the `=` comes
   after the `:` and is a setting, not a label.
3. Two players are the same player only when kind, settings and label are
   all equal. `a=rule rule rule rule` is two different players with a cycle
   of 4 seatings; `a=rule b=rule c=rule d=rule` is four with a cycle of 24;
   `a=rule a=rule rule rule` is two with a cycle of 6; `rule rule rule rule`
   is still one with a cycle of 1.
4. A header written as JSON carries `"label"` for a labelled player and has
   no `label` key for an unlabelled one. `Format` is unchanged and
   `TestPinnedRecord` passes with its pinned hash unchanged.
5. A labelled player plays exactly as the unlabelled one: `Play` of a header
   `a=rule b=rule c=rule d=rule` and of `rule rule rule rule`, same seed and
   game number, give the same scores and winners.

### The sample arithmetic

6. `Sample` holds a set of numbers added one at a time with
   `Add(x float64)` and gives their count (`N() int`), mean
   (`Mean() float64`, 0 when empty), standard deviation with divisor `n-1`
   (`Deviation() float64`, 0 for fewer than two numbers) and margin,
   `1.96 × deviation / √n` (`Margin() (float64, bool)`). Worked example: after adding 2, 4, 4, 4, 5, 5,
   7, 9 the count is 8, the mean 5, the deviation 2.13809 and the margin
   1.48162, each to within 1e-5.
7. A sample of fewer than two numbers has no margin: `Margin` returns
   `(0, false)`. A sample of two or more equal numbers has a margin of
   exactly 0, `true`.
8. Adding 1e9+1, 1e9+2, 1e9+3 gives a deviation of 1 to within 1e-6 (the
   arithmetic does not lose the spread of large, close numbers).

### The report

9. `NewReport(header) (Report, error)` returns an empty report for a valid
   header and an error for an invalid one. `(*Report).Add(game) error` adds
   a game. It returns an error, and changes nothing, when the game's number
   is not the count of games already added (so games are always added in
   order from 0), when that number is not below the header's games, or when
   the winners are not between one and four different seats from 0 to 3.
   `Report` has the fields `Games int`, `Standings []Standing`,
   `Pairs []Pair`, `Neighbours []Neighbour` and `Seatings []int`.
10. `Standings` holds, for each different player in the order first named,
    what the summary holds today: seats, total score, wins (a joint win
    split equally among the winners) and faults. The existing behaviour of
    these four is unchanged.
11. A `Pair` is `{First, Second int; Score, Wins Sample}`, the two players
    as indexes into `Standings`. `Pairs` holds one entry for each pair of different players `(i, j)`,
    `i < j`, in the order (0,1), (0,2), (0,3), (1,2), (1,3), (2,3) as far as
    the players go. A run of one different player has no pairs.
12. Each pair holds two samples with one number for each game, first player
    less second:
    - **score:** the mean final score of the first player's seats in that
      game less the mean of the second's;
    - **wins:** the first player's share of the win in that game divided by
      the seats it holds, less the same for the second.

    Worked examples, players `rule random random random`, a game seated
    with the rule player in seat 0:
    - scores `[10, 4, 7, 1]`, winner seat 0: score difference `10 − 4 = 6`,
      wins difference `1 − 0 = 1`;
    - scores `[10, 10, 7, 1]`, winners seats 0 and 1: score difference
      `10 − 6 = 4`, wins difference `0.5 − 0.5/3 = 0.33333`.
13. A `Neighbour` is `{Player int; Relation Relation; Other int; Score,
    Wins Sample}`, with players as indexes into `Standings` and `Relation`
    a whole-number type with the constants `Left`, `Opposite` and `Right`
    in that order. `Neighbours` is ordered by player, then relation, then
    the other player, and has no entry with no games. It holds, for each
    different player P, each relation and each different player Q that sat
    in that relation to a seat of P at least once, two samples with one number for each game
    in which it happened: the mean score, and the mean share of the win, of
    those seats of P that had Q in that relation in that game. Q may be P
    itself when P holds several seats. Worked example, players
    `rule random random random`, a game seated rule, random, random, random
    with scores `[10, 4, 7, 1]` and winner seat 1: the rule player has the
    random player to its left with score 10 and win share 0; the random
    player has the rule player to its left once (seat 3, score 1, share 0),
    opposite once (seat 2, score 7, share 0) and to its right once (seat 1,
    score 4, share 1), and has the random player to its left in two seats
    (seats 1 and 2: score 5.5, share 0.5).
14. `Seatings` counts how many games used each seating of the cycle. Over a
    whole run every count equals `games / cycle`.
15. Over a whole run of real games of `rule random random random`, and of
    `a=rule b=rule c=rule d=rule`, the count of games in the neighbour
    sample is the same for all three relations of a given P and Q (the
    balance the seating cycle promises, seen in the report). This is not
    claimed where a player holds exactly two seats: the cycle balances
    seats, and the samples count games.
16. A report is the same value (`reflect.DeepEqual`) whether `Run` used 1
    worker or several, for `rule random random random`,
    `a=rule b=rule c=rule d=rule` and `rule rule random random`.
17. `Run` returns the report it would give if its record were read back and
    each game passed to `Add` in order: for a small real run, decoding the
    record's game lines into a new report gives a `DeepEqual` report.
18. `Print` writes, in this order: the count of games; the standings table
    as today; one line on the seatings (how many, and how many games each
    was used for; every count listed if they are not all equal); and, when
    there are two or more different players, a line stating the sign
    convention (first less second, positive favours the first) and the
    pairs table, then the neighbours table. The pairs table has for each
    pair the mean difference in score with its margin and deviation, and
    the mean difference in share of wins with its margin. The neighbours
    table has, for each P, relation and Q, the games, the mean score with
    its margin and the share of wins with its margin. A margin that does not
    exist is shown as `n/a`. Tests check that each player's name and each
    section appear, and that the sections of a one-player run are absent,
    not the wording.
19. The line marking a run with a faulty move as not valid for comparison is
    printed as today.

### Decision times

20. `Run` returns a `Timing` beside the report: `Timing{Players
    []PlayerTiming}`, with a `PlayerTiming{Player Player; Decisions int;
    Total, Longest time.Duration}` for each different player in the order
    of `Standings`: the decisions it made, the total time they took and the
    longest one. A
    decision is one call of `ai.TakeTurnWith`, timed from before the call
    to after it and credited to the player whose seat was to act.
21. Inside a `testing/synctest` bubble, a game played by four test players
    that each sleep 1 ms in every method gives every player a total of its
    decisions × 1 ms and a longest of 1 ms, and several such games played
    at once on separate goroutines give the same. Over a real run, the
    decisions of each player are the same on 1 worker and on several.
22. No reading of the clock reaches a result: a run inside a
    `testing/synctest` bubble, where the clock stands still at another
    date, gives byte for byte the record of the same run outside it and a
    `DeepEqual` report.
23. `Play(header, number)` keeps its signature and result.

### The program

24. A run writes to standard error, after any warning of a modified build:
    the report, then a table of decision times (player, decisions, mean time
    for a decision, longest), then the closing line as today. Standard
    output still holds the record and nothing else.
25. `simulator control -runs R -games N -seed S -workers W A B C D` plays R
    runs of the four players and writes no record. `-runs` defaults to 100;
    `-games`, `-seed` and `-workers` default as they do for a run. Behind
    it is `Control(ctx context.Context, build Build, players
    [engine.Seats]Player, seed uint64, runs, games, workers int)
    (ControlResult, error)` in `internal/simulator`. Run `r` (from 0) has the
    seed formed from the first 8 bytes, big-endian, of
    `SHA-256("nommie/simulator/control/v1" ‖ S as 8 bytes big-endian ‖ r as
    8 bytes big-endian)`. Each has N games, rounded up to a whole number of
    cycles.
26. `ControlResult` is `{Players []Player; Seed uint64; Runs, Games int;
    Pairs []ControlPair; Faults int}`: the different players, the seed
    given, the runs and the games in each after rounding. A `ControlPair`
    is `{First, Second int; Score, Wins Spread}`, in the order of
    criterion 11, and a `Spread` is `{Above, Zero, Below int}`. The result
    holds, for each pair of different players and for each of score and
    wins, three counts that add up to R: runs whose interval
    (mean ± margin) lay wholly above zero, runs whose interval contained
    zero (`|mean| ≤ margin`), and runs whose interval lay wholly below. It
    also holds the total faults over all runs.
27. The same arguments give the same result, and the number of workers does
    not change it.
28. It prints to standard output: the players, runs, games in each run and
    seed; a table of the counts of criterion 26; a line saying that players
    that are the same are expected to contain zero in about 95 runs of 100;
    and, if any fault occurred, the line that marks runs as not valid for
    comparison. It exits 0 whatever the counts are. The warning of a
    modified build goes to standard error as for a run. No decision times
    are shown.
29. `control` with four copies of one unlabelled player is an error (there
    is no pair to compare), as are `-runs` below 1, a missing or malformed
    player, and an interrupt before the runs are complete. A drawn seed
    (no `-seed`) is printed so the check can be repeated.
30. A first argument other than `control` is a run, exactly as today.

## Decisions

1. **Two copies of one configuration are told apart by a label,
   `label=spec`.** The check that no false difference is reported needs one
   player under two names, and today two players with the same kind and
   settings are one player however they are named. *Rejected:* comparing
   names as typed, since `rule` and `rule:ReadBids=true` would then be two
   players by an accident of typing and the seating cycle would change with
   spelling; a flag that makes all four seats different, since it cannot
   seat two of one against two of the same; building the check as a test
   with access to unexported code, since the check is statistical and is
   run as a command.
2. **The label is part of the header, as an optional field, and the format
   name does not change.** A record with no label is byte for byte what it
   was, so the pinned record stands. No program yet reads a record, so no
   reader can be misled by the new field.
3. **The report is a function of the header and the games added in order,
   and nothing else.** `NewReport` and `Add` are exported and `Run` uses
   them. Comparing two runs (the next step) will feed a report from a file
   through the same door, and a report can be tested from made-up games
   without playing any. Reading a record from a file is not built here.
   *Rejected:* a report only `Run` can build.
4. **`Report` replaces `Summary`.** The type, its constructor and its tests
   are renamed and extended; nothing keeps the old name.
5. **One number for each game, and the ordinary interval.** Scores at one
   table depend on each other, so a pair's difference is taken within each
   game and the games are the sample. The margin is `1.96 × deviation /
   √n`. *Rejected:* Student's t in place of 1.96: it differs by under 6% at
   24 games and under 1% at 100, needs a table or a dependency, and no
   decision is taken on runs smaller than that; treating a seating cycle as
   the unit, since fresh cards make games independent and the fixed pattern
   only makes the ordinary interval slightly too wide.
6. **A sample is kept as a count, a running mean and a running sum of
   squared deviations (Welford's method),** not as a sum and a sum of
   squares, which loses the spread when the numbers are large and close.
   Games are added in order, so the result is the same on any number of
   workers.
7. **The deviation of each score difference is printed.** It is what says
   how many games a given margin needs (`n = (1.96 × deviation / margin)²`),
   which the design leaves open until a run shows it.
8. **The seatings are one line, not a table.** A completed run uses every
   seating equally by construction. The counts are still made by counting,
   and all are listed if they ever differ, so a fault in the cycle would
   show.
9. **Neighbour results carry margins too,** from the same sample type, with
   one number for each game. Without one, a reader cannot tell a neighbour
   effect from noise.
10. **A decision's time is the time of the whole turn function,** read from
    a clock in the game loop and kept apart from the game: it goes to
    `Timing`, never to `Game` or `Report`. The design bans the clock from
    the game loop so that it cannot reach a result; that rule becomes "no
    reading of the clock reaches a result", criterion 22 holds it, and
    section 4 of the design and the matching sentence of
    `docs/simulator.md` are reworded to say so. *Rejected:* wrapping each player to time only its
    own method, since the random player is seated by its labels with no
    player value to wrap, and the turn's overhead is microseconds against
    the 50 ms the sampling player is allowed; a breakdown by bid, trump and
    card, until a player's cost is seen to differ by kind.
11. **The `time` package is called directly and tests fake it with
    `testing/synctest`,** as `.claude/rules/go-conventions.md` says under
    "Time". Inside a bubble the clock moves only when a goroutine sleeps,
    so a test player that sleeps gives each decision an exact length on any
    number of goroutines. *Rejected:* a clock passed in as a function,
    which that convention rules out and which, shared between workers,
    could not give exact lengths.
12. **`Run` returns `(Report, Timing, error)`.** Timing differs between two
    identical runs, and the report must not.
13. **Both control checks are one command that repeats a run over many
    seeds and counts where each interval fell.** Given one player under two
    labels it shows the share of intervals that contain zero; given a
    strong and a weak player it shows the difference found every time. It
    gives no verdict, since it cannot know whether the players named are
    meant to differ. It is not run in CI: its counts change whenever a
    player's play changes, and tests do not judge play. *Rejected:* two
    commands; a pass or fail exit status.
14. **Runs of a control check are played one after another, each on all
    workers.** It reuses `Run` unchanged, with the record discarded.
15. **`control` is chosen by the first argument.** No player kind is named
    `control`, and the design already foresees `simulator unpack` in the
    same position.

None of these needs a record in `docs/adr/`: each is cheap to reverse and
none shapes another package, stored data or the API.

## Affected

- `internal/simulator/summary.go`: becomes `report.go` (`Report`,
  `Standing`, `Pair`, the neighbour type, `NewReport`, `Add`, `Print`).
- `internal/simulator/sample.go`: new, `Sample`.
- `internal/simulator/timing.go`: new, `Timing` and its printing.
- `internal/simulator/control.go`: new, the repeated runs and their counts.
- `internal/simulator/player.go`: `Label`, its parsing, and `same`.
- `internal/simulator/run.go`: `Run`'s return values, the clock, the timing
  of each turn. `Play` and the unexported `play` keep their results; the
  timed game is a variant beside them or a parameter of the unexported one.
- `cmd/simulator/main.go`: the `control` command and the new console
  output.
- Tests that name `Summary` or `newSummary` and are to be changed with the
  rename: `TestSummaryTotals`, `TestSummaryJointWinsAreSplitEqually`,
  `TestSummaryFaultsAreCountedPerPlayer` and `TestPrintMarksFaultyRuns` in
  `internal/simulator/internal_test.go`; `TestSummaryCreditsTheSeatedPlayer`
  in `seating_test.go`; `TestGamesFinishedOutOfOrderAreWrittenInOrder` and
  the other callers of `run` in `run_internal_test.go`; the `record` helper
  and `TestRecord` in `simulator_test.go`; `TestWorkersDoNotChangeTheResult`
  and `TestRunRefusesFewerThanOneWorker` in `workers_test.go`;
  `TestBadHeadersAreRefused` and `TestRunWithACancelledContext` in
  `header_test.go`; `TestRecordGoesToStdoutAndSummaryToStderr` in
  `cmd/simulator/main_test.go`. `TestDistinct` in `internal_test.go` gains
  the labelled cases.
- Documents: `docs/simulator.md` (labels, the report and how to read it,
  decision times, the control command); the status line of
  `docs/rewrite/simulator-design.md` and its sections 2 and 6 (labels), 3
  (the seatings as one line) and 4 (the clock in the game loop); `docs/setup/simulator-stream.md`; the
  simulator's status line in `docs/setup/handover-to-claude-code.md`.

Must not change: the bytes of a record without labels and the pinned hash;
`Format`; `internal/ai` and `internal/engine`; the order in which games are
written and added; the `justfile` (`just simulate control …` already passes
its arguments through).

## Open questions

None.

## Tasks

- [ ] `Sample`, with criteria 6 to 8.
- [ ] Labels: parsing, the header field, `same`; criteria 1 to 5.
- [ ] `Report` in place of `Summary`: standings, pairs, neighbours,
      seatings, `NewReport`, `Add`; criteria 9 to 17.
- [ ] `Report.Print`; criteria 18 and 19.
- [ ] The clock in `run`, `Timing`, the new return values of `Run`;
      criteria 20 to 23. The tests of criterion 21 that seat sleeping
      players call unexported code, so they sit inside the package and are
      the implementation session's to write.
- [ ] The run's console output; criterion 24.
- [ ] The control runs and the `control` command; criteria 25 to 30.
- [ ] Give the criteria to the test engineer, with the tests named under
      "Affected" as the ones it may change; then plant faults as
      `docs/testing.md` says. Faults worth planting: a divisor of `n` for
      the deviation; a pair's difference taken over seats and not over
      games; left and right swapped; games added to the report as they
      arrive; an interval that touches zero counted as excluding it.
- [ ] Run the two control checks with `just simulate control`, from a clean
      tree, and record the commands and counts in
      `docs/setup/simulator-stream.md`:
      - no false difference: `-runs 200 -games 240 -seed 1 a=rule b=rule
        c=rule d=rule`;
      - a real difference is found: `-runs 20 -games 240 -seed 1 rule
        random random random`.

      If in the first any count of intervals containing zero is below 180
      or above 199 of 200, or in the second any interval for the rule
      player against the random player is not wholly above zero, stop and
      raise it before going further: the margin is not to be trusted.
- [ ] Update the documents listed under "Affected".

## Notes
