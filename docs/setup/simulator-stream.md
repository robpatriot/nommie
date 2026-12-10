# The simulator: where it stands

Part of step 8, a stream of its own beside the AI players
(`ai-players-stream.md`). `docs/rewrite/simulator-design.md` holds the agreed
design, the reasons, what was dropped and the build order; read it before
working on the simulator. `docs/simulator.md` describes what is built; D-31
records the decisions.

Step 1 of the design's build order is done: `just simulate` plays a run of
games one after another between four named players, seated in a fixed
cycle, and writes the record to standard output, with a summary of mean
scores and wins on standard error.

Step 2 is next: the same run on every core, with the record byte-identical
whatever the number of workers. Then the report with margins of error
(step 3), two runs compared game by game (step 4) and bids set against
tricks (step 5). The AI players stream restarts after step 5.

- One game takes about 3 ms on one core with the rule player in one seat and
  7 ms with it in all four.
- A new file inside the checkout marks the build as modified (the `justfile`
  says so at `simulate`). This came from reading and has not been seen on a
  clean tree: check the first run made on one.
