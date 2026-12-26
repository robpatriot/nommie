# 9. Games are stored as facts, in normalised tables

Status: accepted, on 2026-12-13; amended on 2026-12-26

## Context
Postgres is the only store, and a server process holds no game between
requests, so every change loads the game and saves it again. The version
this one replaced also used normalised tables. Its queries worked out
rules, it stored a placeholder for a winner not yet known, and it read a
game with a query for each trick.

## Decision
- A game is stored in normalised tables, and the facts are the
  authority: the seating, each bid, each choice of trump and each card
  played, in order.
- A value that follows from a rule is stored only once it is final, and
  only as the engine stated it. Each can be recomputed from the facts,
  and a test checks that it matches.
- One loader turns rows into the engine's state. It copies stored values
  back and works none out.
- No query decides a rule.
- A finished game keeps every bid and card.
- A finished game's result is four rows of `game_results`, one for each
  seat, written from the engine's event as the game finishes: the seat's
  total and whether it won. The lists of finished games, read far more
  often than a game finishes, read them.

## Alternatives rejected
- **A snapshot of each game in one row.** Normalised tables are the usual
  approach, a game can be inspected with SQL, the database enforces the
  constraints, and a change to the data is an ordinary migration. The
  earlier version's many queries came from how it read its tables, not
  from normalising them.
- **Trimming finished games** to their scores, or to their bids and
  scores. Rows can be removed later and never recovered, so they stay
  until size is a problem.
- **Columns for the result on the seat rows.** They stay empty for every
  game not finished, and are safe only because the seat rows are never
  rewritten after a game finishes, which nothing enforces.
- **Adding up the round scores when a list is read.** It reads up to 104
  rows a game, and needs the engine's rule for the winner where the list is
  built.
- **A rules version on each game.** It can be added later with one value for
  every game that exists.
- **Deleting a user's seats with the user.** It would rewrite finished
  games.

## Consequences
- A new derived value needs the engine to state it in an event before it
  can be stored.
- A finished game is about 1,150 small rows.
- When each bid and card was made is stamped as the row is written. It
  cannot be recovered later for rows already there.
