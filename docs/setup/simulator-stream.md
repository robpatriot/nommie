# The simulator: where it stands

Part of step 8, a stream of its own beside the AI players
(`ai-players-stream.md`). `docs/rewrite/simulator-design.md` holds the agreed
design, the reasons, what was dropped and the build order; read it before
working on the simulator. `docs/simulator.md` describes what is built; D-31
records the decisions.

Steps 1 to 5 of the design's build order are done, and the simulator's
first version is complete. `just simulate` plays a run of games between
four named players, seated in a fixed cycle, on one worker for each core
(`-workers` to choose), and writes the record only to the file named by
`-o`. On standard output it reports the standings, each pair's difference
in score and in share of wins with a 95% margin, a table of each player's
bids against the tricks it then won, and the time each player takes for a
decision; `-neighbours` adds each player's results by neighbour. A label
(`a=rule`) seats one configuration as two players. `simulator control`
repeats a run over many seeds and counts where each pair's intervals fell.
The record, the report and the bid table are the same whatever the number
of workers. `OpenRecord` and `Next` read a record back, a game at a time,
and refuse one that is incomplete or holds a field they do not know.
`simulator compare FIRST SECOND` pairs two kept records of the same games
with one player changed and reports, for every player, the second run less
the first with its margin. `simulator bids RECORD` plays a kept record's
games again, checks each against the record, and prints the bids against
the tricks cut by hand size, position, chooser and trump (`-by`), for one
player (`-player`) and for each bid value (`-each-bid`).

Nothing more is planned for the simulator until work on a player is
blocked for want of it; the design's next step is a plain dump of one
game. The AI players stream restarts now. Its first task is to calibrate
the rule player's bids from the bid tables. Points for it to raise when it
restarts:

- Make the rule player selectable by a host early, so that a person can
  play it: the only check against the goal.
- Agree the line-ups before tuning, one of copies and one mixed, from the
  players that exist, adding each better player as it arrives. A
  superseded player can be seated later only if it can still be named, as
  a kind or as settings.
- Agree what gain is worth keeping a piece of reasoning for, with the first
  calibration in hand.

The first real tables, from the working tree (so marked as modified code):
240 games, seed 1, `a=rule rule rule rule`, then
`simulator bids -by hand,chose -player a=rule`. The run took 0.7 s on 16
workers and the replay about as long. The rule player bids too low: its
mean tricks exceed its mean bid at almost every hand size, as chooser and
not, and by more as the hand grows (13 cards: bid 4.59 against 5.34 tricks
as chooser, 1.73 against 2.50 otherwise). `low` outweighs `high` from about
7 cards up; it makes 52% of its bids overall and about 40% of those of 9
cards or more. `mean tricks` overstates a hand (a player past its bid takes
every trick it can), so these say where to look, not by how much.

- One game takes about 3 ms on one core with the rule player in one seat and
  7 ms with it in all four.
- 2400 games of `rule rule rule rule`, seed 1, on a 4-core cloud machine:
  21.5 s on one worker, 8.7 s on four (2.5 times as fast). The two records
  had the same SHA-256.
- The tests of stopping and ordering in `internal/simulator` force the order
  of games with channels inside `testing/synctest` and run under
  `-count=20` with the race detector. Two planted faults passed the first
  version of those tests: adding to the summary as games arrive, and
  returning the first error to arrive. The made-up games now have 3, 2 and 1
  joint winners in turn, so the share of wins depends on the order of adding
  in its last digit, and game 10 of the failure test waits for game 12 to
  fail first. A test of ordering needs inputs where order shows.
- The two control checks, run before the report's first merge, from the
  working tree (so marked as modified code; the mark does not change play):
  - `just simulate control -runs 200 -games 240 -seed 1 a=rule b=rule
    c=rule d=rule`: for the six pairs, intervals containing zero in 191,
    195, 185, 193, 188 and 189 runs of 200 for score, and 186, 192, 190,
    189, 187 and 187 for wins. About 190 is expected; none came near 200,
    so the balanced seating does not make the margins noticeably wide.
    2 min 39 s on 4 cores.
  - `just simulate control -runs 20 -games 240 -seed 1 rule random random
    random`: the rule player above the random player in all 20 runs, for
    score and for wins.
- The first real comparison, from the working tree (so marked as modified
  code): 2400 games, seed 1, `a=rule rule rule rule` against
  `a=rule:ReadBids=false rule rule rule`. The changed player: score -1.17,
  margin ±0.50, deviation 12.56; wins -2.5% ±1.5%. The other player: score
  +0.19 ±0.26, wins +0.8% ±0.5%. For contrast, the pair `a` less `rule` in
  the second run's own report: score -0.21, margin ±1.15, deviation 28.81.
  Pairing the games cut the deviation by more than half, so the same margin
  needs about a fifth of the games, and it found a difference that the
  single run did not. In the baseline's own report, `a` less `rule`, one
  configuration under two names, lay just above zero (+1.16 ±1.15): the one
  comparison in twenty that looks real by chance. The paired comparison is
  not misled by it, since it sets each player against itself. Each run took
  about 8 s on 4 cores.
- A baseline must name the player under test with a label. In
  `rule rule rule rule` the four seats are one player, and a change to one
  seat changes the seating pattern, which the comparison refuses.
- The tests of `simulator compare` write records to the test's temporary
  folder: the command reads files, and nothing else exercises the paths it
  puts in its errors.
- The test of what a run of the control check counts as touching zero sits
  inside the package: through the public interface an interval that
  touches zero cannot be built. A difference of zero in every game, mean
  and margin both 0, is the case that happens (two players that never
  win), and it counts as containing zero.
- A decision's time is read in the game loop and goes only to `Timing`. The
  tests of exact times seat players that sleep inside `testing/synctest`,
  where the clock moves only while every goroutine sleeps.
- Replay is the check that a record still matches the code: a game whose
  scores, winners or faults differ names the game. A build of another
  commit is refused before any game, with both values, since it would
  otherwise fail at an arbitrary game.
- The bid table's samples are read from the engine's events, and a test
  inside the package counts them again from the finished state, working
  out position and chooser from the rules. A test of a failing player (one
  that panics when bidding) shows the fallback's bid is counted as the
  engine recorded it.
- The tests of a run's output compare standard output with what `Report`,
  `BidTable` and `PrintNeighbours` print, up to the decision times, which
  vary.
