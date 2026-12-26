# 25. A server process holds nothing that matters

Status: accepted, on 2026-12-13; amended on 2026-12-26

## Context
The site is for friends and family, and one server process would carry
it. Being able to run several is a goal all the same, and so is
replacing a server without interrupting games. The rules that allow it
are costly to add to code written without them.

## Decision
The code follows these rules from its first line, whatever the number of
processes running:

- A server process holds no authoritative state. Everything that matters
  is in Postgres, and any process can serve any request.
- Two changes to one game are settled in the database, by a lock on the
  game's row, never by a lock in the process or a goroutine for each
  game.
- Sessions are in the database.
- Background work, AI moves included, is safe with several processes:
  a move is stored under the game's lock, and only at the version it was
  worked out from, so a duplicate attempt is harmless.
- No request needs to reach the process that served the last.
- What a process keeps in memory is either its own, such as which of
  its streams watch which game, or only an optimisation, such as its
  rate-limit counters or its list of the games whose AI moves it is
  making.

No extra component is run until one is needed.

## Alternatives rejected
- **Live games held in the memory of one server process.** Simpler, but
  it rules out a second process and makes every restart interrupt play.

## Consequences
- A restart loses nothing. A page reconnects and reads the game from
  the database.
- Every change loads the game and saves it, where a process holding the
  game would only change it in memory.
- A rule broken unnoticed shows only when a second process runs, so a
  test runs two against one database.
