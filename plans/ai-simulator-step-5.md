# The simulator, step 5: bids set against tricks, and short output

## Goal

The simulator counts every bid made in a run against the tricks the bidder
then won, for each different player, so that a player's bidding can be
calibrated. A run's report gains a short table of them. A new command,
`simulator bids RECORD`, plays a kept record's games again and prints the
counts cut by hand size, by position in the bidding order and by trump
situation. Nothing is added to the record: its games replay in seconds.

The step also makes every command's output short by default, because the
output is read by an agent after every run: the record is written only to a
file that is named, the report goes to standard output, the table of
neighbours is printed only on request, and the bid tables print one row for
each group unless more is asked for.

This is the last step of the simulator's first version. The AI players
stream restarts after it, and its first task is to calibrate the rule
player's bids from these tables.

Background to read first: `docs/simulator.md` (what is built),
`docs/rewrite/simulator-design.md` section 5 (the agreed design of this
table; this plan departs from its sections 2 and 5 on where the counts are
kept and where the record goes, and updates them), `docs/game-rules.md`
(bidding and scoring).

## Acceptance criteria

Terms used below:

- **A sample** is one bid: one seat in one round. A game has 26 rounds and
  4 seats, so 104 samples.
- **A different player** is as in `docs/simulator.md`: the four players
  named, less repeats, in the order first named. A sample belongs to the
  different player that held the seat.
- **A cell** is the count of one different player's samples that share all
  of: hand size, position, chose, trump, bid and tricks.
  - *hand*: the cards dealt to each seat in the round, 2 to 13.
  - *position*: the bidder's place in the round's bidding order, 1 to 4.
    1 bids first; 4 is the dealer.
  - *chose*: true when the bidder chose trump in that round.
  - *trump*: true when the round was played with a trump suit, false when
    with no trumps.
  - *bid*: the tricks bid. *tricks*: the tricks the bidder won in the round.

### Counting

1. A run counts one sample for each seat of each round of each game. For
   every different player, its cells add up to 26 times the seats it held
   over the run.
2. Over a whole run of `G` games, checked through the public interface on a
   run with the rule player and the random player:
   - the cells at each position add up to `26 × G`;
   - the cells with chose true add up to `26 × G`;
   - `count × tricks`, summed over every cell, is `184 × G` (184 cards are
     dealt to each seat over a game, and every trick is won by one seat);
   - the cells with trump false add up to 4 times the cells with trump
     false and chose true;
   - the sum of every score in the record's game lines equals, summed over
     every cell, `count × (tricks + 10 when tricks equals bid)`. This ties
     the table to the engine's scoring: if the scoring rule changes, this
     fails.
3. The table of a run equals a count made independently from the engine:
   for a small run, replay each game and count each seat's bid, tricks,
   dealer and trump from the completed rounds the engine's finished state
   holds, working out position and chooser from `docs/game-rules.md`. This
   test sits inside the package and is the implementation session's. It
   replays each game itself, with `engine.StartWithoutPregame` and
   `ai.TakeTurnWith` from the game's seed and seated players, to the
   `engine.Finished` state; the game loop is not changed to hand a state
   out.
4. A move that a player failed to make and a fallback replaced still gives
   a sample: the bid counted is the bid the engine recorded. Only a player
   that fails can show this, and none can be named in a header, so this
   test sits inside the package and is the implementation session's.
5. The table does not depend on the number of workers: 1 worker and several
   give equal `Cells()`. The same header gives the same table on every run.
6. A run that is interrupted, or ended by a failed game or a failed write,
   returns an error and no table, as it returns no report today.

### Replay

7. `Replay(ctx, build, record, workers)` plays every game of the record's
   header again, on the given number of workers, and returns the report
   and the table of bids. For a record that `Run` wrote under the same
   build it returns the report `Run` returned (it prints the same) and the
   table `Run` returned (equal `Cells()`), on any number of workers.
8. `Replay` reads the record to its end and refuses, with an error that
   names the game:
   - a game whose scores, winners or faults differ from the game played
     again (the error says the game did not replay as recorded);
   - anything `RecordReader.Next` refuses: a record cut short, a gap, more
     games than the header counts.
   Checked by reading a record written by `Run` with one score altered,
   and one with its last game line removed.
9. `Replay` refuses, before playing a game, a build whose `Commit`, `Go` or
   `Arch` differs from the header's: the error names the field as the
   header spells it (`commit`, `go` or `arch`) and gives both values. `Modified` is not compared: a record from modified code is
   replayed, and criterion 8 catches a game that then differs.
10. When `ctx` is done `Replay` begins no further game and returns an
    error.

### The table

11. `BidTable.Print(w, options)` writes one line, the convention:
    `high: the bid was more than the tricks won; low: fewer. lost: points short of making the bid, the bid plus 10 less the round's score.`
    then one table, laid out as the report's tables are, with
    `text/tabwriter` and columns aligned right. Its first row is the column
    names.
12. The columns are, in order: `player`; one for each cut given, in the
    order given and headed by the cut's name (`hand`, `position`, `chose`,
    `trump`); `bid`, only when `EachBid` is set; then `n`, `made`,
    `high 1`, `high 2`, `high 3+`, `low 1`, `low 2`, `low 3+`, `mean bid`,
    `mean tricks`, `lost`.
13. Rows are grouped by player and then by the values of the cuts given.
    Only groups with at least one sample appear. Players are in the order
    first named; within a player, groups are in ascending order of the cuts
    in the order given: hand and position by number, `chose` with `yes`
    before `no`, `trump` with `suit` before `none`. With no cut a player has
    one group.
    - Without `EachBid` a group is one row, for every sample of the group.
    - With `EachBid` a group is one row for each bid value that has a
      sample, ascending, then the row for every sample, whose `bid` is
      `all`.
14. With `Player` set, only the rows of the different player with that name
    (`Player.Name`, as first named) are written. A name that is no
    different player of the run is an error that lists the names, and
    nothing is written.
15. For the samples of a row:
    - `n` is their number;
    - `made` is the share whose tricks equal the bid;
    - `high 1`, `high 2` and `high 3+` are the shares whose bid is above
      the tricks by 1, by 2, and by 3 or more; `low 1`, `low 2` and
      `low 3+` the shares whose bid is below the tricks likewise;
    - `mean bid` and `mean tricks` are means;
    - `lost` is the mean, over every sample of the row, of
      `bid + 10 − (tricks, plus 10 when tricks equals bid)`: 0 for a bid
      made.
    Shares print as percentages with one decimal (`41.0%`), means with two
    (`2.67`).
    Worked example, one player's samples with bid 3: tricks 3 in 50, 2 in
    20, 1 in 10, 0 in 5, 4 in 10, 5 in 4 and 7 in 1. The row is `n` 100,
    `made` 50.0%, `high 1` 20.0%, `high 2` 10.0%, `high 3+` 5.0%, `low 1`
    10.0%, `low 2` 4.0%, `low 3+` 1.0%, `mean bid` 3.00, `mean tricks`
    2.67, `lost` 5.33 (`(11×20 + 12×10 + 13×5 + 9×10 + 8×4 + 6×1) / 100`).
16. `ParseBidCuts` reads a list of `hand`, `position`, `chose` and `trump`
    joined by commas. The empty string gives no cut. An unknown name, a
    name given twice and an empty item (`hand,,chose`) are errors that name
    the item. White space is not trimmed, so `hand, chose` holds the
    unknown name ` chose`.
17. `NewBidTable(h, cells)` returns the table of a run with the given
    cells, so that a table for a worked example is built from a few. It
    refuses a header that cannot be played, a cell whose `Player` is not
    one of the run's different players and a cell whose `Count` is below 1.
    Two cells that differ only in `Count` are added together. `Cells`
    returns the cells with a count of 1 or more, in ascending order of
    `Player`, `Hand`, `Position`, `Chose` (false first), `Trump` (false
    first), `Bid`, `Tricks`.

### The report and the record

18. `Report.Print` writes what it wrote before, less the sentence and the
    table of neighbours. `Report.PrintNeighbours(w)` writes that sentence
    and table, with no blank line before them, and writes nothing for a run
    of one different player. `Report.Neighbours` holds what it held.
19. `simulator [-o FILE] [-neighbours] …` plays a run.
    - With `-o FILE` the record is written to that file, with the bytes
      it had on standard output before. The file is created or emptied
      once the flags and the players have been read and the header made,
      and before the first game is played: a run refused for its
      arguments creates no file and leaves an existing one as it was.
      Without `-o` no record is written.
    - A file that cannot be created ends the run before a game is played,
      exit 1, the reason on standard error.
    - A run that is interrupted or fails leaves in the file the record cut
      short that it wrote to standard output before.
    - Standard output holds, in order: the line marking a build that
      matches no commit, when it is one; the report; a blank line; with
      `-neighbours`, the neighbours and a blank line; the bid table of
      criterion 11 with no cut, no player and without `EachBid`; a blank
      line; the decision times; the last line, as before.
    - Standard error holds nothing on a run that succeeds.
20. The record's format stays `nommie-simulator/1`, and the same header
    gives the same bytes as before this step. `TestPinnedRecord` passes
    unchanged.

### The commands

21. `simulator bids [-by CUTS] [-player NAME] [-each-bid] [-workers W] RECORD`
    reads a kept record, replays it as criterion 7 says with the program's
    own build, and writes to standard output: a first line marking a build
    that matches no commit, in the words a run uses, when the header's
    build or the program's is modified; then `N games; seed S`; then the
    table of criterion 11 for the options given. When any standing of the
    report `Replay` returned holds a fault, the last line is
    `A player made faulty moves: this run is not valid for comparison.`
    `-workers` defaults as a run's does and must be 1 or more.
22. `simulator bids` with no record, with more than one, with a `-by` that
    criterion 16 refuses, with a `-player` that criterion 14 refuses, with
    a file that cannot be opened or with a record that `OpenRecord` or
    `Replay` refuses, exits 1 with the reason on standard error, prefixed
    by the record's path when the fault is in the record or its replay,
    and writes nothing to standard output.
23. The usage text lists `-o`, `-neighbours` and the `bids` command.
24. `simulator control` and `simulator compare` print what they printed
    before, each line on the stream it was on: `control` still marks a
    build that matches no commit on standard error.

## Decisions

1. **The counts are not stored. `simulator bids` plays the record's games
   again.** A game is a pure function of the header and its number, and
   2400 games of the rule player replay in about 8 seconds on 4 cores (a
   decision takes about 50 microseconds). A record is valid only under the
   commit that wrote it, so a kept baseline is short-lived and gains little
   from carrying its own tables. The record keeps its one rule: final
   scores, and replay recovers the rest. Replaying also checks every game
   against its recorded scores, which the simulator promised and no command
   did.
   Rejected:
   - a closing line of the record holding the counts, as
     `simulator-design.md` had it: a new format, a reader that checks the
     line, and a line that cannot be checked against the games without
     playing them anyway. Worth building only if a player becomes slow
     enough that replay is costly;
   - each round's bids and tricks on every game line: the record grows
     about sixfold;
   - printing the tables only from a run, with no command on a record: a
     second cut of the same games would need the run named again by hand.
2. **`Replay` refuses a build that differs in commit, Go version or
   processor type before it plays.** Another build would fail criterion 8
   at some game with a message that points at the record, not at the
   cause. A modified build is replayed: the working tree is where most runs
   are made, and the check of each game is the guard.
3. **The record goes to a file named by `-o`, and to nowhere without it.**
   A record on standard output with a forgotten redirect puts about 60
   bytes a game in front of whoever reads the output. A run made to read
   its report needs no record. The program creates the file after it is
   built, so a record named inside the checkout no longer marks its own
   run as built from modified code. It still marks the next build, and an
   untracked file blocks the cleanup of a worktree, so records are still
   kept outside the checkout. An existing file is replaced without asking,
   as a redirect replaced it.
   Rejected: keeping standard output and refusing a terminal, which does
   not help an agent, whose output is not a terminal.
4. **A run's report goes to standard output,** the line marking a build
   that matches no commit included. It was on standard error only because
   the record held standard output. `control` and `compare` already write
   their results there, and neither is changed.
5. **The neighbours are printed only with `-neighbours`.** They are 36 of
   the 63 lines of a report of four different players, and they check the
   seating, not a change to a player. `Report` still counts them.
6. **One bid table, with the player as its first column, one row for each
   group by default.** The same printing serves the run's short table (no
   cut: one row for each player) and the command. Rows for each bid value
   are asked for with `-each-bid`, and one player with `-player`, so that
   `-by hand,chose -player a=rule` is 24 rows where every bid of every
   player would be several hundred.
   Rejected: a table for each player under its name, and a separate
   summary with its own columns: two layouts to specify and test.
7. **The full cross-count is held in memory:** every combination of
   player, hand, position, chose, trump, bid and tricks that occurred. Any
   cut, alone or combined, is printed from it, and the distribution of
   tricks is exact. The bidding of the rule player weighs a bid as the
   chooser apart from a bid under another's trump, so crossing two cuts
   (`-by hand,chose`) is the question calibration asks.
8. **The table is a type of its own, `BidTable`, not part of `Report`.**
   A `Report` is a function of the header and the game lines, so a record
   read back gives the same one. The bid counts are not in the game lines.
   `Run` returns `(Report, BidTable, Timing, error)`; its callers change.
9. **Samples are taken from the engine's events in the game loop.** The
   simulator implements no rule, so it does not work out who bids first or
   who chooses trump. In one round: `RoundStarted` gives the round's number
   (hand size from `engine.HandSize`); the nth `BidMade` is position n;
   `TrumpChosen` names the chooser and the trump (`engine.NoTrumps` or a
   suit); `RoundScored` gives each seat's bid and tricks. The events
   returned by `engine.StartWithoutPregame`, discarded today, hold the
   first `RoundStarted`. Rejected: working position and chooser out from
   the dealer and the bids in the finished state, which would state two
   rules outside the engine. Criterion 3 does exactly that, in a test, as
   the independent check.
10. **`lost` uses `engine.ExactBidBonus` and one point for a trick.** That
    is the one piece of scoring the table knows. It is needed to say what
    making the bid would have scored, which no event gives. The last part
    of criterion 2 fails if the engine's scoring stops matching it.
11. **Rows show shares, with `n` beside them, and no margin of error.** The
    samples of one game are not independent, so the ordinary margin would
    be wrong, and the design asks for the distribution. `n` says how much a
    row is worth.
12. **`Run` and `Replay` share the machinery that plays games on workers
    and takes them in order.** The unexported `run` is given, besides the
    function that plays a game, what to do with each game in order: `Run`
    writes it; `Replay` reads the record's next game and compares. Each
    adds the game to the report and its samples to the table in that
    order. `timedPlay` returns a game's samples beside its times; `play`
    and the exported `Play` keep their signatures and drop the samples.
13. **Not in this step:** bid tables in `simulator compare` (two kept
    records are each read with `simulator bids`), a dump of one game, and
    the later measures of the design (how often a leading bid is outbid,
    trump choices, trump leads).

No decision here needs a record in `docs/adr/`: each is cheap to reverse
and none shapes stored data, the record's format being unchanged.

## Affected

- `internal/simulator/run.go`: the game loop reads events and returns a
  game's samples beside its `Game`; `run` takes what to do with each game
  in order and adds its samples to the table; `Run`'s result. The function
  given to `run` to play a game returns the samples too, so the tests that
  give made-up games give made-up samples. `Format` does not change.
- A new file in `internal/simulator` for the bid table. Public interface:
  - `type BidCell struct { Player, Hand, Position int; Chose, Trump bool; Bid, Tricks, Count int }`;
  - `type BidTable`, with `Players []Player` (the different players) and
    `Cells() []BidCell`;
  - `type BidCut`, with `ByHand`, `ByPosition`, `ByChose`, `ByTrump`;
  - `type BidPrint struct { Cuts []BidCut; Player string; EachBid bool }`;
  - `func NewBidTable(h Header, cells []BidCell) (BidTable, error)`;
  - `func ParseBidCuts(s string) ([]BidCut, error)`;
  - `func (t BidTable) Print(w io.Writer, o BidPrint) error`.
- `internal/simulator`, beside `Run`:
  `func Replay(ctx context.Context, build Build, r *RecordReader, workers int) (Report, BidTable, error)`.
- `internal/simulator/report.go`: `Print` loses the neighbours;
  `func (r Report) PrintNeighbours(w io.Writer) error`.
- `internal/simulator/control.go`: the call of `Run`.
- `cmd/simulator/main.go`: `-o`, `-neighbours`, the report on standard
  output, the bid table in a run's report, the `bids` command, the usage
  text and the package comment.
- `justfile`: the comment above `simulate`, which describes a redirect:
  it names `-o` and keeps the advice to write outside the checkout, with
  the reasons of decision 3.
- Existing tests that call `Run`, read the record from standard output or
  the report from standard error, or expect the neighbours in `Print`.
  They fall to two hands by their package clause:
  - `package simulator_test`, the test engineer's: found in
    `compare_test.go`, `control_test.go`, `header_test.go`,
    `label_test.go`, `record_test.go`, `report_test.go`,
    `simulator_test.go`, `timing_test.go` and `workers_test.go`;
  - `package simulator` and `package main`, the implementation session's:
    `run_internal_test.go` (the made-up games given to `run`),
    `timing_internal_test.go` (it calls `timedPlay`), and `cmd/simulator`'s
    `main_test.go`, `control_test.go` and `compare_test.go`.
    `internal_test.go` and `seating_test.go` call `play`, whose signature
    does not change.
- Documents:
  - `docs/simulator.md`: running with `-o`; the rule to keep records
    outside the checkout, reworded with the reasons of decision 3; where
    the report goes; the
    neighbours on request; the bid table and the `bids` command; replay
    and its checks. Under "Reading it", three rules:
    - a result is confirmed on a new seed before it is kept, not only a
      surprising one;
    - a change to a player's code is compared only behind a setting in
      `ai.Settings`, since two commits are never compared;
    - the bid tables show where to look and the paired difference in score
      decides. `mean tricks` overstates a hand, because a player past its
      bid takes every trick it can; and a calibration made against copies
      moves again once every seat has changed, so it is repeated until it
      settles.
    And one rule for the commands: default output is short, and detail is
    asked for by a flag that narrows it.
  - `docs/setup/simulator-stream.md`: what was built, what the first real
    tables showed, and these points for the AI players stream to hear when
    it restarts:
    - make the rule player selectable by a host early, so that a person
      can play it: the only check against the goal;
    - agree the line-ups before tuning, one of copies and one mixed, from
      the players that exist, adding each better player as it arrives. A
      superseded player can be seated later only if it can still be named,
      as a kind or as settings;
    - agree what gain is worth keeping a piece of reasoning for, with the
      first calibration in hand.
  - `docs/rewrite/simulator-design.md`: the status line; sections 2 and 5,
    where they put the record on standard output and the counts in a
    closing line or a summary beside the record; section 6, where it
    plans around a decision of 50 ms (the allowance was a guess, and the
    rule player takes about 50 microseconds); sections 7 and 12, so that
    the next step is a plain dump of one game, short by default (a line
    for each round, the play of one round on request), with the scores
    behind a decision left for later, and so that everything after it is
    built only when work on a player is blocked for want of it, the
    opponent pool being line-ups written down until then.
  - `docs/setup/handover-to-claude-code.md`: the simulator's status line.
  - `docs/rewrite/decisions.md`, D-31: no line of it changes unless one
    says where the record is written.

Must not change:

- `internal/engine` and `internal/ai`. Everything needed is exported.
- How a game is played and the record's bytes: the same header and number
  give the same `Game`, and the same header the same record.
- `RecordReader`, `Comparison` and `ControlResult`, and what `compare` and
  `control` print.
- What `Report` counts. Only what `Print` writes changes.
- The promise that the number of workers reaches no result.

## Open questions

None.

## Tasks

- [ ] Collect a game's samples from the events in the game loop, the
      events of `engine.StartWithoutPregame` included.
- [ ] `BidTable`: `NewBidTable`, counting and `Cells`.
- [ ] `run` takes what to do with each game in order and adds its samples;
      `Run` returns the table; `Control` follows.
- [ ] `Replay`.
- [ ] `ParseBidCuts` and `Print`.
- [ ] `Report.Print` without the neighbours; `PrintNeighbours`.
- [ ] `cmd/simulator`: `-o`, `-neighbours`, the report and the bid table on
      standard output, the `bids` command, usage and package comment.
- [ ] Bring the existing tests of `package simulator` and `package main`,
      as "Affected" lists them, into line with `Run`'s result, the
      record's file and the report's stream.
- [ ] Give the acceptance criteria to the test engineer, less those kept
      for the implementation session, naming to it the existing tests of
      `package simulator_test` listed under "Affected" that `Run`'s result
      and `Print` break. Check
      its diff, then plant faults one at a time: a sample given to the
      wrong player, position counted from the wrong bidder, chooser taken
      as the dealer, `lost` without the bonus, a replay that does not
      compare the winners, a replay that accepts a record cut short.
- [ ] Write the tests that sit inside `internal/simulator`: criteria 3 and
      4.
- [ ] Write the tests of `cmd/simulator` for criteria 19 and 21 to 24,
      which sit in package `main`.
- [ ] Run a real run and read its output for sense and for length:
      `just simulate -games 240 -seed 1 -o <a file outside the checkout> a=rule rule rule rule`,
      then `just simulate bids -by hand,chose -player a=rule <that file>`.
- [ ] Update the documents listed under "Affected".
- [ ] Request the `code-reviewer`, then run `scripts/generate --check`,
      `scripts/test backend --integration` and `scripts/vuln`.

## Notes
