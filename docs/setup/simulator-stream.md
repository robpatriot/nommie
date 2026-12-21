# The simulator: where it stands

Part of step 8, a stream of its own beside the AI players
(`docs/future-ideas-ai.md`). `docs/simulator.md` describes what is built and
how to use it. The record's format is decided in ADR 0059.

The first version is complete: `simulator worth` sets the chance Reckoner
gives each card at the deal against how often it won. Nothing more is built
until a player is blocked for want of a simulator feature.

## Speed

One game takes about 3 ms on one core with Reckoner in one seat, 7 ms with
it in all four. 2,400 games of four Reckoners take 21.5 s on one worker and
8.7 s on four. A paired comparison needs about a fifth of the games of an
unpaired one for the same margin.

## Next, as a player needs it

Each item is built when work on a player is blocked for want of it, not
before. In rough order:

1. **Unpack**, for diagnosing a loss: `simulator unpack <run> <game>`.
   It refuses unless the build matches the header, replays the game and
   refuses unless its scores match the record. It writes a public layer
   (every deal, bid, trump choice, card and trick winner, and each round's
   score) and a private layer (at each decision, the view the player was
   given and the score it gave each legal choice). Text for a person or a
   language model, and JSON for tools; a round can be selected. First, a
   plain dump of one game, short by default; the scores wait until a player
   needs them. Needs the scores behind a decision, below.
2. **Outliers:** the games a player lost, and those furthest from its own
   average, as the games to unpack. Once deals are replayed, the measure is
   the score less what others made in the same seat with the same cards.
3. **More measures,** counted during a run like the bid table: how often a
   bid that led the bidding was then outbid, by hand size, tricks left
   unclaimed and the number still to bid; and for styles, how high each
   player bids, what it chooses as trump and how often it leads trumps.
4. **Saved runs over time:** named fixed line-ups for regression checks,
   and a line-up's results over time. An earlier version is compared through
   its saved run on the same master seed, since one program holds one
   version of the code.
5. **An opponent pool:** a named list of players from which the other seats
   are drawn by the seed, recorded in the header and never changed under its
   name. Results are compared only within one pool. It holds the current best
   player, crude players and, once they exist, the memory levels. The AI work
   chooses its members.
6. **Batches:** switch-off (the full player less one idea, for each idea) and
   build-up (the bare player plus one idea), and a sweep over one or two
   settings, shown side by side. A winner is confirmed on a different master
   seed.
7. **Replayed deals within a run:** the same cards under each arrangement.
   Worth building when a player is slow enough that games are scarce.
8. **The memory dial:** any player at any memory setting, perfect included,
   set for each seat and recorded in the header. Waits on the AI work.

## Needed from the player interface

- **The scores behind a decision,** for unpack: a function in `internal/ai`,
  beside `TakeTurnWith`, that takes the same state and players and returns
  the scored choices for the move due. It builds the view and derives the
  seed as the real move does, so the scores are those the move was chosen
  from. A player with no scores to offer, such as the random player, returns
  none. Made with unpack, by agreement with the AI work.
- **Memory as a dial outside the player.** Today's `PlayingView` holds
  completed tricks exactly, so a forgotten card cannot be expressed. A view
  type that can say "not remembered" is made by the AI work. Until then every
  player has perfect memory.

The engine needs no change.

## Open points

- **How many games a result needs** is not known until a run shows how much
  scores vary. Expect thousands, not hundreds, for small differences in an
  unpaired run, and fewer for two paired runs.
- **What the first opponent pool holds.** The AI work chooses. Whether the
  random player is a member is open: Reckoner beat it in 149 games of 150, so
  such tables say little.
- **A reference player** built from the Heuristic player with the simulator was
  planned and is not built. Reckoner and the random player are the first two.
- **Rejected, and not to be reopened without asking:**
  - Seating at random. The fixed pattern balances exactly.
  - Running until a result is significant, or a mode that plans the number
    of games. The margin says what a run showed.
  - Every combination of ideas in an ablation. The cost doubles with each idea.
  - An automatic optimiser. A sweep comes first.
  - Rating scales such as Elo. Direct differences with margins say more.
  - One player object living through a game. Players stay stateless, as in
    production.
  - A separate analysis script. One program, one language.
  - Output options such as compression, two formats or detail levels. One
    format.
  - A single headline measure. Win share and score are both shown, and a
    disagreement between them is a finding.
  - A time limit on a decision. The AI work bounds decisions by counted work
    (ADR 0054), so runs replay identically.
