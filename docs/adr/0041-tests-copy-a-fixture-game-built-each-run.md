# 41. Tests copy a fixture game built each run

Status: accepted, on 2026-12-15; amended on 2026-12-28

## Context

Many integration tests need a finished game, or a game late in play, but
not the play that leads to it: to list it, leave it out of a list, refuse a
change to it, damage it, or play its last round. A game is about 866
stored changes, and loading reads every stored row, so a game stored near
its end still needs all the earlier ones. Playing those games was most of
the integration tier's time, and the tier is on the path every merge waits
on.

## Decision

Each integration run plays one fixture game into its template database,
with `storage.Save`, before any test starts, and checks that it loads back
as played. Its rows are kept in a schema of their own, `fixture`, and the
game tables and users are left empty. A test that needs such a game copies
the fixture's rows into the game tables with `storagetest.CopyFinished`,
giving the copy its own name, host, seats and times, and choosing either
the finished game or the start of a round. Only the API's whole-game test
plays a game from its start to its finish.

## Alternatives rejected

- **Writing a game's rows in bulk:** a second implementation of the rows
  `storage.Save` writes, which would drift from it without failing.
- **A fixture stored in the repository:** its rows depend on the schema,
  on `storage.Save` and on the engine's deal and scoring. Loading does not
  replay a game, so a stale fixture would still load, and tests would pass
  on rows the code could no longer write. Keeping it current needs a
  generate step and a check that plays the game anyway.
- **The fixture in the game tables:** tests that count every user or list
  every game would see it, and each such test, now and later, would have
  to leave it out.
- **Several fixtures, with different deals:** a whole game each per run,
  to catch only a list that shows one game's result against another.

## Consequences

- A run spends about a second building the fixture before any test starts.
- Every copy has the same deal and the same result. Its seats, host, name
  and times are the test's.
- A copy marks no move as a stand-in's, even for a seat a human left. A
  test of those marks plays its own game.
- A test that checks every move checks a short stretch from a copy, not a
  whole game.
