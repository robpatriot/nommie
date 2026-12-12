# The simulator: where it stands

Part of step 8, a stream of its own beside the AI players
(`ai-players-stream.md`). `docs/rewrite/simulator-design.md` holds the agreed
design, the reasons, what was dropped and the build order; read it before
working on the simulator. `docs/simulator.md` describes what is built; D-31
records the decisions.

Steps 1 to 3 of the design's build order are done: `just simulate` plays a
run of games between four named players, seated in a fixed cycle, on one
worker for each core (`-workers` to choose), and writes the record to
standard output. On standard error it reports the standings, each pair's
difference in score and in share of wins with a 95% margin, each player's
results by neighbour, and the time each player takes for a decision. A
label (`a=rule`) seats one configuration as two players.
`simulator control` repeats a run over many seeds and counts where each
pair's intervals fell. The record and the report are the same whatever the
number of workers. `NewReport` and `Add` build a report from a header and
games, which is the door a record read back from a file will use.

Next is step 4, two runs compared game by game; then step 5, bids set
against tricks. The AI players stream restarts after step 5. Reading a
record back from a file is not built yet; step 4 needs it.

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
- The test of what a run of the control check counts as touching zero sits
  inside the package: through the public interface an interval that
  touches zero cannot be built. A difference of zero in every game, mean
  and margin both 0, is the case that happens (two players that never
  win), and it counts as containing zero.
- A decision's time is read in the game loop and goes only to `Timing`. The
  tests of exact times seat players that sleep inside `testing/synctest`,
  where the clock moves only while every goroutine sleeps.
