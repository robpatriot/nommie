# 9. Games are stored as facts, in normalised tables

Status: accepted, on 2026-12-13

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

## Alternatives rejected
- **A snapshot of each game in one row.** Normalised tables are the usual
  approach, a game can be inspected with SQL, the database enforces the
  constraints, and a change to the data is an ordinary migration. The
  earlier version's many queries came from how it read its tables, not
  from normalising them.
- **Trimming finished games** to their scores, or to their bids and
  scores. Rows can be removed later and never recovered, so they stay
  until size is a problem.
- **A rules version and a visibility column on each game.** Either can be
  added later with one value for every game that exists.
- **Deleting a user's seats with the user.** It would rewrite finished
  games.

## Consequences
- A new derived value needs the engine to state it in an event before it
  can be stored.
- A finished game is about 1,150 small rows.
- When each bid and card was made is stamped as the row is written. It
  cannot be recovered later for rows already there.
