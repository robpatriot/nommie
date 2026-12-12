# The simulator: where it stands

Part of step 8, a stream of its own beside the AI players
(`ai-players-stream.md`). `docs/rewrite/simulator-design.md` holds the agreed
design, the reasons, what was dropped and the build order; read it before
working on the simulator. `docs/simulator.md` describes what is built; D-31
records the decisions.

Steps 1 and 2 of the design's build order are done: `just simulate` plays a
run of games between four named players, seated in a fixed cycle, on one
worker for each core (`-workers` to choose), and writes the record to
standard output, with a summary of mean scores and wins on standard error.
The record and the summary are the same whatever the number of workers.

Step 3 is next: the report with margins of error, and the time each player
takes for a decision on the console. Then two runs compared game by game
(step 4) and bids set against tricks (step 5). The AI players stream
restarts after step 5.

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
