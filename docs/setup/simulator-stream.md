# The simulator: where it stands

Part of step 8, a stream of its own beside the AI players
(`ai-players-stream.md`). `docs/simulator.md` describes what is built and
how to use it; D-31 records the decisions; `docs/rewrite/simulator-design.md`
holds the agreed design, the reasons, what was dropped and the build order.

Steps 1 to 5 of the design's build order are done, and the simulator's
first version is complete. Since then the AI players stream added
`simulator worth`, which sets the chance Reckoner gives each card at the
deal against how often it won. Nothing more is planned until work on a player
is blocked for want of it; the design's next step is a plain dump of one
game.

## For the AI players stream

Its first task is to calibrate Reckoner's bids from the bid tables.
Points for it to raise when it restarts:

- Agree the line-ups before tuning, one of copies and one mixed, from the
  players that exist, adding each better player as it arrives. A
  superseded player can be seated later only if it can still be named, as
  a kind or as settings.
- Agree what gain is worth keeping a piece of reasoning for, with the first
  calibration in hand.

At commits before the one that renamed it, the simulator wrote
Reckoner's kind `rule`, so a command run at such a commit uses that word.

**The first bid tables:** 240 games, seed 1, `a=reckoner reckoner reckoner reckoner`, then
`simulator bids -by hand,chose -player a=reckoner`. Reckoner bids too
low: its mean tricks exceed its mean bid at almost every hand size, as
chooser and not, and by more as the hand grows (13 cards: bid 4.59 against
5.34 tricks as chooser, 1.73 against 2.50 otherwise). `low` outweighs
`high` from about 7 cards up; it makes 52% of its bids overall and about
40% of those of 9 cards or more. `mean tricks` overstates a hand (a player
past its bid takes every trick it can), so these say where to look, not by
how much.

**The first paired comparison:** 2400 games, seed 1, `a=reckoner reckoner reckoner
reckoner` against `a=reckoner:ReadBids=false reckoner reckoner reckoner`. The changed player:
score -1.17 ±0.50, wins -2.5% ±1.5%. The same pair within one run's own
report had a deviation more than twice as large, so pairing needs about a
fifth of the games for the same margin. About 8 s for each run on 4 cores.

## Measurements

- One game takes about 3 ms on one core with Reckoner in one seat,
  7 ms with it in all four. 2400 games of `reckoner reckoner reckoner reckoner` take 21.5 s
  on one worker and 8.7 s on four, with identical records.
- The control checks behaved as expected: about 190 runs in 200 with
  intervals containing zero for one configuration under four labels, and
  Reckoner above the random player in all 20 runs against three
  random players.

## Learned the hard way

- A test of ordering needs inputs where order shows. Two planted faults
  passed the first tests of stopping and ordering in `internal/simulator`
  (adding to the summary as games arrive, and returning the first error to
  arrive). The made-up games now have 3, 2 and 1 joint winners in turn, so
  the share of wins depends on the order of adding, and game 10 of the
  failure test waits for game 12 to fail first. The tests force the order
  with channels inside `testing/synctest` and run under `-count=20` with
  the race detector.
- The tests of exact decision times seat players that sleep inside
  `testing/synctest`, where the clock moves only while every goroutine
  sleeps.
- The tests of a run's output compare standard output with what `Report`,
  `BidTable` and `PrintNeighbours` print, up to the decision times, which
  vary.
