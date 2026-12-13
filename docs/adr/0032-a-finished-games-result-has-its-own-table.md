# 32. A finished game's result is stored in a table of its own

Status: accepted, on 2026-12-13

## Context
The lists of finished games show each seat's total and who won. The
totals follow from the round scores and the winner from a rule of the
engine, and the lists are read far more often than a game finishes.

## Decision
When a game finishes, four rows are written to `game_results`, one for
each seat, from the engine's event: the seat's total and whether it won.
The lists of finished games read them. A row exists only once its value
is final.

## Alternatives rejected
- **Columns for the result on the seat rows.** They mix seating with
  results, stay empty for every game not finished, and are safe only
  because the seat rows are never rewritten after a game finishes, which
  nothing enforces.
- **Adding up the round scores when a list is read.** It reads up to 104
  rows a game, and needs the engine's rule for the winner where the list
  is built.

## Consequences
- No query decides who won.
- The table repeats what the round scores say, so a test replays stored
  games and checks that it matches.
- An abandoned game has no rows, and so is in no list of finished games.
