# 26. Announcements between processes carry no data, and go through Postgres

Status: accepted, on 2026-12-13

## Context
A change committed by one server process must reach streams held by any
other. A message between processes can be lost.

## Decision
- A process that commits a change announces it to every process. The
  announcement says which game or user changed and who should look
  again, never what changed: it holds no state and no version.
- The process holding a stream reads the current state from Postgres
  and decides what to send. Nothing may depend on an announcement
  arriving: every stream also checks for itself after a silence.
- Announcements travel by Postgres's `LISTEN` and `NOTIFY`, behind a
  small interface.
- Every announcement goes through the database, to the process that
  made it as to the others.

## Alternatives rejected
- **State, or the engine's events, in the announcement.** A lost one
  would then lose something, and it would go to every process alike
  whatever each viewer may see.
- **A version in the announcement.** The reader must read the game
  anyway, and a version would only invite deciding from the
  announcement.
- **Redis or NATS to carry them.** Something more to run. Either can be
  added later as another implementation of the interface.
- **Waking the process's own streams directly.** One process would then
  never exercise the path that two depend on.

## Consequences
- Several processes hear each other with nothing else to run.
- A lost announcement delays an update until the stream's own check and
  loses nothing.
- Each wake-up costs a read of the database, by every stream it wakes.
- Each process holds one connection that listens, outside the pool, and
  wakes every watcher whenever it reconnects.
