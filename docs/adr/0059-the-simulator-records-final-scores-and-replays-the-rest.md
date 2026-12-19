# 59. The simulator's record holds final scores, and a replay recovers the rest

Status: accepted, on 2026-12-19

## Context
The simulator plays thousands of games in one run, and it is run again and
again while a player is tuned. A record is read back by the reports and
by `simulator bids` and `simulator worth`, and a game is examined by playing
it again. Every game's seed, seating, bids and cards follow from the run's
header and the game's number, so they need not be stored. A replay that gives
other scores has found a fault, so the record must also let a game be checked.

## Decision
- The header holds everything constant across a run: the build, the players
  with their settings, the master seed and the number of games.
- Each game's line holds its number, the final score of each seat, the seats
  named as winners and the moves each player failed to make legally.
- Nothing else is stored. A replay plays each game again from the header and
  the game's number, and refuses the record if its scores, winners or faults
  differ from the game played.
- A replay refuses a build whose commit, Go version or processor type differs
  from the header's. The promise of identical replay holds only under those
  three.

## Alternatives rejected
- **Storing every action of every game.** The record grows by about 870
  decisions a game, and it repeats what the seed and the replay
  already give, so it could disagree with them.
- **Storing each game's seed, seating, bids or cards.** Each follows from the
  header and the game's number, so storing them adds a second copy that can
  disagree with the first.
- **Storing the scores behind each decision.** Needed only for diagnosis,
  where a replayed position can be scored again. Storing them for every game
  would make every run pay for a rare need.

## Consequences
- Records stay small, and a run of thousands of games replays in seconds.
- Any change to how a player chooses changes what a replay plays, so an old
  record is compared only under the commit that wrote it.
- A record shows the games it kept and nothing about their decisions. Looking
  inside a game means playing it again.
- Per-decision detail, if ever needed in a record, is a change of format
  that a later record would have to declare.
