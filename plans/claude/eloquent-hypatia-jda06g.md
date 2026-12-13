# The simulator, step 4: two runs compared game by game

## Goal

Two runs of the simulator on one seed, with the same number of games and
the same players but for one, are the same games with one thing changed:
the same cards, the same seats and the same opponents. This unit reads two
kept records back from their files, pairs them game by game, and reports
what the change did to each player, with a 95% margin of error. It is how
two configurations of an AI player are compared on the same deals, and it
needs far fewer games than two unrelated runs.

It adds two things: a reader of records, which later steps also need, and
`simulator compare FIRST SECOND`.

Read `docs/simulator.md` and section 5 of
`docs/rewrite/simulator-design.md` before starting.

## Acceptance criteria

Names in `code` are the public interface of `internal/simulator` given
under "Decisions". "A record" is what `Run` writes: a header line, then a
line for each game.

### Reading a record

1. The record `Run` writes for a small run (for example 8 games of
   `a=rule random random random`, seed 1), read back with `OpenRecord` and
   `Next`, gives a header equal to the run's header and games equal, in
   order, to `Play(header, n)` for each number; after the last game `Next`
   returns `io.EOF`, and returns it again if called again.
2. A `Report` built with `NewReport` and `Add` from a record read back
   prints the same bytes as the `Report` that `Run` returned for that run.
3. `OpenRecord` returns an error, and no reader, for: empty input; a first
   line that is not a JSON object; a header with another `format`; a header
   whose `games` is not a whole number of its seating cycles; a header
   naming a player of unknown kind; a header with a field no header has.
4. `Next` returns an error that is not `io.EOF` for each of these. Unless
   another text is given, the error contains "game N", where N is the
   number of the game that was due:
   - the record ends before the number of games its header gives: the
     error contains "cut short: 5 of 8 games" for a record of 8 with 5;
   - a game whose number is not the next one (a gap, a repeat, a start
     other than 0);
   - anything after the last game the header counts, other than white
     space: the error contains "more than 8 games" for a record of 8;
   - a value that is not a JSON object, or a game with a field no game
     has;
   - a game with no winners, more than four, a winner seat outside 0 to 3,
     or a seat named twice.
5. Once `Next` has returned an error other than `io.EOF`, every later call
   returns an error.
5a. A record is a stream of JSON values separated by white space. `Run`
   writes one to a line, but the reader does not require it: a record with
   its line breaks replaced by spaces reads the same.

### What may be compared

For 6 to 9, headers are built with `NewHeader` and may then have fields
changed.

6. `NewComparison(first, second)` succeeds when the two headers have the
   same seed, the same games, the same `Build.Commit`, `Build.Go` and
   `Build.Arch`, the same seating pattern, and exactly one different player
   whose kind or settings differ between the runs. Example that succeeds:
   `a=rule random random random` against `a=random random random random`.
   Example with the changed player in two seats:
   `a=rule a=rule random random` against
   `a=rule:ReadBids=false a=rule:ReadBids=false random random`.
7. It returns an error when any of the following holds. The checks are
   made in this order and the first to fail gives the error, which contains
   the text quoted:
   - either header fails the checks `NewReport` makes of a header (that
     check's own error, prefixed "first run: " or "second run: ");
   - the seeds differ ("seeds differ"); the numbers of games differ
     ("numbers of games differ");
   - the commit ("commits differ"), the Go version ("Go versions differ")
     or the processor type ("processor types differ") differs;
   The remaining three contain "seating patterns differ", "no player
   differs" and "more than one player differs" in turn:
   - the seating patterns differ: `rule rule rule rule` against
     `rule:ReadBids=false rule rule rule` (one player against two; give
     both headers 4 games, so that the games do not differ), and
     `a=rule random random random` against `random a=rule random random`
     (the same players named in another order);
   - no player differs in kind or settings: a header against itself, and
     `a=rule random random random` against `b=rule random random random`;
   - more than one player differs: `a=rule b=rule random random` against
     `a=rule:ReadBids=false b=rule:RuffVoid=0.5 random random`.
8. Labels need not be the same in the two runs, so long as the seating
   pattern is: `a=rule random random random` against
   `b=rule:ReadBids=false random random random` succeeds. `Modified` need
   not be the same either.
9. (A definition, tested only through 6 to 8.) The seating pattern of a
   header is, for each of its four players in the
   order named, which of its different players that is, numbered in the
   order first named: `a=rule random random random` is 0,1,1,1 and
   `random a=rule random random` is 0,1,0,0.

### What is measured

Worked examples use made-up games, as the tests of `Report` do; the
headers are real.

10. `Comparison.Players` holds one entry for each different player: the
    changed player first, then the others in the order first named. Each
    entry gives the player as the first run names it and as the second
    does, and `Changed` is true for the first entry only.
11. `Add(first, second)` takes the next game of each run. It refuses, and
    changes nothing, when either game's number is not the count of games
    added so far, when that number is not in the run, or when either game's
    winners fail the checks of criterion 4.
12. After every game is added, for each player, with one number for each
    game:
    - `FirstScore` and `SecondScore` are samples of the mean final score of
      the seats the player held in that game, in each run;
    - `FirstWins` and `SecondWins` are samples of the mean share of the win
      of those seats, where a game with `k` winners gives each `1/k`;
    - `Score` is a sample of the second run's number less the first's, and
      `Wins` likewise.
    The seat a player holds in game `g` is the one the seating cycle gives,
    the same in both runs and the same as `Report` uses.
    Worked example, which the tests must include: headers
    `a=rule random random random` and `a=random random random random` of 4
    games; in game 0 the changed player holds seat 0. If the first run's
    game 0 has scores 50, 40, 30, 20 with winner seat 0 and the second
    run's has 35, 45, 30, 20 with winner seat 1, game 0 adds -15 to the
    changed player's `Score` and -1 to its `Wins`; the other player, in
    seats 1 to 3, has a mean score of 30 in the first run and 95/3 in the
    second, so +5/3 is added to its `Score`, and its share of the win is 0
    then 1/3, so +1/3 is added to its `Wins`.
13. `FirstFaults` and `SecondFaults` count, for each player, the faulty
    moves of its seats over each run.
14. Two real records compared from their files give the same `Comparison`
    as the same games given to `Add` directly from `Play`.
15. The mean of a player's `FirstScore` equals the mean score of that
    player in the first run's `Report` (its standing's score divided by its
    seats), to within floating-point rounding; the same for the second run
    and for the share of wins.

### The printed comparison

16. `Print` writes, in order:
    - the line `N games; seed S`, as in `8 games; seed 1`;
    - the line `Differences are the second run less the first: a positive
      one favours the second. Margins are 95%.` (one line in the output);
    - a table whose headings are, in order: `first`, `second`, `changed`,
      `score 1`, `score 2`, `difference`, `margin`, `deviation`, `wins 1`,
      `wins 2`, `difference`, `margin`; and one row for each player in the
      order of criterion 10. A row holds the player's name in the first
      run, its name in the second, `*` under `changed` for the changed
      player and nothing for the others, its mean score in each run, the
      difference with its margin and deviation, its share of wins in each
      run as a percentage, and the difference with its margin.
    Numbers are formatted as `Report.Print` formats those of a pair:
    means `%.2f`, a score difference `%+.2f`, shares `%.1f%%`, a
    difference of shares `%+.1f%%`, margins with `±`, and a sample of fewer
    than two games shows its margin as `n/a`.
17. When either header has `Modified` true or an empty commit,
    `Unversioned` is true and the output's first line is `Built from code
    that matches no commit: these runs cannot be tied to a version.` When
    any player made a faulty move in either run, the last line is `A player
    made faulty moves: this comparison is not valid.`
18. `Print` returns the error of a writer that fails.

### The command

The command's tests call the `run` function of `cmd/simulator/main.go`,
as its existing tests do: "exits 0" is `run` returning nil, "exits 1" is
`run` returning an error, and what the error says is checked on the error
returned, which `main` prints to standard error.

19. `simulator compare FIRST SECOND` reads the two files, writes the
    printed comparison, with its lines of criterion 17, to standard output
    and nothing to standard error, and exits 0. The program's own build is not consulted: it plays no
    game.
20. It exits 1 and writes nothing to standard output when a file cannot
    be opened or fails any check of criteria 3 and 4: the error contains
    the path of the file at fault as it was given. When the runs do not
    match it does the same, with the error of criterion 7. Nothing is
    written to standard output until both records have been read to their
    end.
21. Any number of arguments other than two prints the usage and exits 1.
    The usage of `simulator` with no command lists `compare`.
22. Neither file is held in memory whole: the two are read in step, a game
    of each at a time. (Shown by the code and the review, not by a test.)

### Checks to run and record

23. A real comparison is run from the working tree and its result written
    into `docs/setup/simulator-stream.md`, beside the control checks:
    2400 games, seed 1, `a=rule rule rule rule` against
    `a=rule:ReadBids=false rule rule rule`, both records kept outside the
    checkout. Record the changed player's score difference, margin and
    deviation from the comparison, and for contrast the deviation and
    margin of the pair `a` less `rule` in the second run's own report. The
    figures are a measurement, not a test: nothing fails on them.

## Decisions

None is marked ADR: each is cheap to reverse and `docs/simulator.md`
describes it.

1. **The comparison reads two kept records.** A baseline is played once
   and reused against many candidates, which matters once a player costs
   seconds a game, and the reader is needed by later steps. Rejected: one
   command that plays both runs (replays the baseline every time and builds
   no reader), and offering both forms (more to build than the step needs).
2. **The difference is the second run less the first,** so the first file
   is the baseline and a positive number favours the change. The printed
   comparison states the convention.
3. **A strict match.** The runs must share seed, games, commit, Go version,
   processor type and seating pattern, and exactly one different player may
   differ in kind or settings. A mistyped opponent, or a change of code
   mixed with a change of settings, is refused, where a looser rule would
   print a plausible number. Runs from a modified tree are allowed and
   marked, as a run is. Rejected: allowing different builds (a difference
   could come from the code, and an old record's settings read under newer
   code would give a newer setting zero, not its default; comparing across
   commits belongs to the later step on saved runs), and allowing any
   number of changed players.
4. **The seating pattern must match, not the labels.** The cycle of
   seatings follows from which of the four named players are the same, so
   two runs give each seat to the corresponding player only when that
   pattern is equal. A label changes nothing in play, so it is not compared
   and a difference in label alone is not a changed player. Consequence to
   document: the baseline must name the player under test as a different
   player from its opponents, with a label, as in `a=rule rule rule rule`.
5. **Every player gets a row,** the changed one first. Scores are not
   zero-sum, so the opponents' rows show whether the changed player gained
   by its own play or at the others' cost. Rejected: the changed player
   alone, which hides that.
6. **One number for each game,** as in the report: for a player in several
   seats the seats are averaged within the game first, and the games are
   the sample. Games are independent, so the interval is the ordinary one
   that `Sample` gives.
7. **An incomplete record is refused,** not compared as far as it goes: a
   part of a seating cycle is not balanced.
8. **Reading is strict about content, not layout.** A field unknown to
   the header or a game is an error
   (`json.Decoder.DisallowUnknownFields`), so a record of another layout
   or from other code is not half read. One value to a line is not
   required: the decoder reads a stream, and enforcing lines would add
   code that protects nothing. The format stays
   `nommie-simulator/1`: the record does not change.
9. **The interface,** in `internal/simulator`:

   ```go
   // OpenRecord reads and checks the header of a record.
   func OpenRecord(r io.Reader) (*RecordReader, error)
   func (r *RecordReader) Header() Header
   // Next returns the next game, or io.EOF after the last game of a
   // complete record.
   func (r *RecordReader) Next() (Game, error)

   func NewComparison(first, second Header) (Comparison, error)
   func (c *Comparison) Add(first, second Game) error
   func (c Comparison) Print(w io.Writer) error

   type Comparison struct {
       Games   int
       Seed    uint64
       // Unversioned reports that either run was built from modified code
       // or from an unknown commit.
       Unversioned bool
       Players []Compared
       // unexported: the seating cycle and the run's number of games
   }

   type Compared struct {
       First, Second             Player
       Changed                   bool
       FirstScore, SecondScore   Sample
       FirstWins, SecondWins     Sample
       Score, Wins               Sample
       FirstFaults, SecondFaults int
   }
   ```

   `Comparison` mirrors `Report`: built from headers, fed games in order,
   printed. The checks of a game's winners now made inside `Report.Add`
   move to one unexported function that `Report.Add`, `Comparison.Add` and
   `RecordReader.Next` all call.
10. **The comparison goes to standard output,** as the control check's
    result does: the command writes no record. The mark for unversioned
    runs is part of the printed comparison, so a kept comparison carries
    it.

## Affected

- `internal/simulator`: new `record.go` (the reader) and `compare.go` (the
  comparison); `report.go` only for the shared check of a game's winners.
- `cmd/simulator/main.go`: the `compare` command and the usage text.
- `docs/simulator.md`: reading a record back, comparing two runs, how to
  name the baseline, how to read the table. It currently says reading back
  "would give" the same report; it now does.
- `docs/rewrite/simulator-design.md`: the status line (steps 1 to 4 built).
- `docs/setup/simulator-stream.md`: what was built, the measurement of
  criterion 23, what comes next (step 5), anything learned the hard way.
- `docs/setup/handover-to-claude-code.md`: the simulator's status line.

Must not change: the record's layout and `Format`; any byte of a record or
report of an existing run (the pinned record test must pass untouched);
`internal/ai` and `internal/engine`; the `control` command.
`docs/rewrite/decisions.md` needs no change: D-31 already says two runs on
one seed are compared game by game.

## Open questions

None.

## Tasks

- [ ] Move the checks of a game's winners out of `Report.Add` into a
      shared function; existing tests still pass.
- [ ] `record.go`: `OpenRecord`, `RecordReader`.
- [ ] `compare.go`: `NewComparison`, `Add`, `Print`.
- [ ] `simulator compare` in `cmd/simulator/main.go`, with the usage text.
- [ ] Tests from criteria 1 to 18 by the `test-engineer` subagent, given
      this plan and the interface; then plant faults as `docs/testing.md`
      says. Suggested faults: first less second in place of second less
      first; summing seats without averaging; pairing game `g` with `g+1`;
      accepting a record one game short; skipping the check of the commit.
- [ ] Tests of the command (criteria 19 to 21) by the implementation
      session: `cmd/simulator` is package `main`.
- [ ] Run criterion 23 and record its figures.
- [ ] Update the documents listed under "Affected".
- [ ] `code-reviewer`, then `scripts/generate --check`,
      `scripts/test backend --integration` and `scripts/vuln`.

## Notes
