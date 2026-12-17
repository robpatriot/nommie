# The simulator: where it stands

Part of step 8, a stream of its own beside the AI players
(`ai-players-stream.md`). `docs/simulator.md` describes what is built and
how to use it; D-31 records the decisions; `docs/rewrite/simulator-design.md`
holds the agreed design, the reasons, what was dropped and the build order.

The first version is complete, and `simulator worth` sets the chance
Reckoner gives each card at the deal against how often it won. Nothing more
is planned until work on a player is blocked for want of it; the design's
next step is a plain dump of one game.

## Speed

One game takes about 3 ms on one core with Reckoner in one seat, 7 ms with
it in all four. 2,400 games of four Reckoners take 21.5 s on one worker and
8.7 s on four. A paired comparison needs about a fifth of the games of an
unpaired one for the same margin.
