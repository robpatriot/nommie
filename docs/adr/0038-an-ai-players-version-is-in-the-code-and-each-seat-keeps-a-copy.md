# 38. An AI player's version is in the code, and each seat keeps a copy

Status: accepted, on 2026-12-14; amended on 2026-12-26

## Context
Players see a version beside each AI player, so that they can tell when it
plays differently from the one they last met. A version is major.minor:
two whole numbers that each count up, so 2.10 follows 2.9. How a
personality plays is in the code, so its version changes with the code,
and a deployment can change it while games are under way. Difficulty is a
setting of the same player, not a player of its own.

## Decision
The current version of each personality is held in `internal/ai`, one for
each personality and none for each difficulty. Each AI seat keeps a copy
in `game_seats`, as two nullable `smallint` columns, `ai_version_major`
and `ai_version_minor`, set exactly when the personality is. The game
service stamps the copy when a seat is filled or changed and again when
the game starts; the engine keeps it as a label it never looks up. A
stored copy is read as it is and never checked against the code: it says
what the seat was stamped with. The schema checks only that it is whole.

A personality's name names a player, never a technique. A stronger way of
playing arrives under the same name with a higher version, so the names in
stored seats and in the API outlive any one technique.

## Alternatives rejected
- A name that says how a player plays, such as `rule` for Reckoner: it
  becomes untrue in every stored seat once the player plays another way.
- A table of versions in the database: a second copy of what the code
  says, to keep in step with every deployment.
- A separate table of AI seats holding the personality, difficulty and
  version: "a seat is an AI exactly when it has an AI row" cannot be a
  `CHECK`, as it is on one row, and every read and write of the seats
  would touch two tables.
- The version as text: text sorts 1.10 before 1.9.
- The version as one number: 2.10 would equal 2.1.
- A history of versions apart from the seats: finished games keep their
  seat rows, so the version last played against is a query.

## Consequences
- Raising a version is a change to one line of code, made in the change
  that alters how the player plays.
- A deployment while a game waits to start leaves no stale label, since
  the start stamps every seat again. A deployment during play leaves the
  label stale for the rest of that game.
- A seat stored without a version fails loudly, at the schema.
- Since a stored version is never compared with the code, nothing reports
  that a game is being played by a newer version than its label says.
