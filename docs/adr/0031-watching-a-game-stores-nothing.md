# 31. Watching a game stores nothing

Status: accepted, on 2026-12-13

## Context
People watch games they are not playing in. The version this one
replaced stored each spectator as a member of the game. A spectator
arriving moved the game's version, reordered the lobby's lists and sent
an update to every player. Its rules for reading were also uneven: any
signed-in user could read a game's state, while its history and its live
updates needed membership.

## Decision
- Any signed-in user may see any game: its state, its history and its
  live updates. Only a seated player is sent a hand, and only their own.
- Watching is only viewing. Nothing is stored for it, and who is
  watching changes neither the game's version nor any list.

## Alternatives rejected
- **A stored membership for each spectator.** Someone looking at a game
  would then change it for everyone playing.

## Consequences
- One rule decides what a caller may see, for every call and stream.
- Nobody can be shown who is watching. A count could be taken from the
  open streams without storing anything.
- Games restricted to invited people would need this decision made
  again.
