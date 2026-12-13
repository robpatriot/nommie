# 9. Games are stored as facts, in normalised tables

Status: accepted, on 2026-12-13

## Context
Postgres is the only store, and a server process holds no game between
requests, so every change loads the game and saves it again. The version
this one replaced also used normalised tables. Its queries worked out
rules, it stored a placeholder for a winner not yet known, and it read a
game with a query for each trick.

## Decision
A game is stored in normalised tables: the game, its seats, rounds, bids,
tricks and plays, with round scores and a finished game's result.

- **The facts are the authority:** the seating, each bid, each choice of
  trump and each card played, in order.
- **A value that follows from a rule is stored only once it is final, and
  only as the engine stated it,** in the transaction of the fact that
  settled it: a round's dealer, a trick's leader and winner, a round's
  scores, the game's phase, a finished game's result. Each can be
  recomputed from the facts, and a test replays the facts through the
  engine and checks that each matches.
- **One loader** turns rows into the engine's state, and everything goes
  through it. It copies stored values back and works none out. Rows that
  do not fit together are an error, never something to guess from.
- **No rule in SQL.** A query fetches rows by key and in order. None
  decides who won.
- **What is not known yet is null,** never a placeholder. Constraints
  hold ranges, order and uniqueness, and each closed set is a database
  enum.
- **Every game table is keyed by the game's id first,** so a whole game
  is read with a fixed number of queries.
- **A finished game keeps every bid and card.**

`docs/storage.md` describes the tables.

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
- **Pointers on the game to its current round and trick, a trick's lead
  suit, and the parts of a round's score.** Each repeats what other rows
  say.
- **An id of its own for every row,** with round, trick and play chained
  by those ids. Reading a game then costs a query for each trick.
- **Deleting a user's seats with the user.** It would rewrite finished
  games.

## Consequences
- A stored game replays exactly, and a stored value that disagrees with
  the replay is a fault in the writer that a test finds.
- A new derived value needs the engine to state it in an event before it
  can be stored.
- The bids and plays are also the record of play. No log of events is
  kept beside them.
- A finished game is about 1,150 small rows.
- When each bid and card was made is stamped as the row is written. It
  cannot be recovered later for rows already there.
