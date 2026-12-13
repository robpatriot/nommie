# 6. Deals are derived from the game's seed, in a permanent format

Status: accepted, on 2026-12-13

## Context
The engine generates no randomness, yet each of a game's 26 rounds needs
a shuffled deal and the game needs a first dealer. A stored game must
give the same hands every time it is loaded, for as long as it is kept.

## Decision
Each game has a seed of 32 bytes, generated outside the engine when the
game is created and stored with it. The engine derives every random
value from it:

- A stream of bytes for each purpose, drawn from SHA-256 in counter mode
  over the seed, a label naming the purpose and its version, the round
  and a counter.
- A round's deal is a Fisher-Yates shuffle of the deck driven by that
  round's stream. The first dealer comes from a stream with a label of
  its own.

No hand is stored. A hand is the round's deal less the cards its seat
has played.

The derivation is a permanent format. Tests pin known deals and fail on
any change to it.

## Alternatives rejected
- **A library shuffle or random generator, seeded.** Its output could
  change between Go versions, which would alter the hands of games
  already played.
- **Storing each hand.** Rows that repeat what the seed and the plays
  already say, and a second thing that could disagree with them.

## Consequences
- A game replays exactly from its seed and its moves, on the server, in
  tests and in the simulator.
- Changing how a value is derived changes every stored game. A new
  derivation needs a new label, and each game would then have to record
  which one dealt it.
- Whoever holds a game's seed knows every hand of every round, so the
  seed never leaves the server.
