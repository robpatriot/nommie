# 11. A change to a game is one transaction, opened in one layer, behind a lock on the game's row

Status: accepted, on 2026-12-13; amended on 2026-12-26

## Context
Several people and AI players act on one game, and any server process
may take any request, so two changes to a game can arrive at the same
moment in different processes. A change reads the game, asks the engine
and writes several rows. The version this one replaced opened
transactions in its handlers, and had its tests run a handler inside the
test's own transaction. That needed a transaction passed in through the
request and two paths through the code.

## Decision
- **One transaction for each change:** lock the game's row, check the
  version, load, ask the engine, write, move the version on, commit.
- **An AI player's move is chosen before its transaction.** The game is read
  with no lock, the player chooses with no connection held, and the
  transaction then locks the row and stores the move only if the version is
  the one read. Every change moves the version on, so the game need not be
  loaded again. A move whose version has gone is dropped and chosen anew.
- **The lock comes first** (`SELECT ... FOR UPDATE`). Changes to one game
  queue briefly behind it, and none fails part-way through its writes.
- **Who may act is decided inside the transaction,** from the game just
  loaded. A move in the card game needs a seat, and the engine's answer
  to which seat a player holds is the only way to one.
- **Transactions are opened in one layer.** `internal/gameservice` has a
  function for each operation on a game, and it opens the transaction.
  `internal/storage` takes a transaction and never begins one. Handlers
  call the service and never see one.
- **Announcing a change comes after the commit** and may fail without
  failing the response.
- **A read that takes no lock runs at the repeatable read isolation
  level.** A game is read with several queries, and at the default level
  a change that commits between two of them gives a game that never
  existed.

## Alternatives rejected
- **A lock in the process, or a goroutine for each game.** It settles
  nothing between two processes.
- **The version check alone, with no lock.** Two changes at once would
  both begin to write, and one would fail part-way.
- **Choosing an AI's move inside its transaction,** as every other change is
  worked out. A player may think for tens of milliseconds, where the engine
  answers at once, and a connection and the game's lock would be held
  meanwhile.
- **The versioned update of the game's row first, in place of the lock,** for
  AI moves. It is correct and saves a short query, but it reorders the save
  that every change shares, or gives AI moves a save of their own.
- **Transactions opened by handlers and passed down from tests.** The
  test's needs then shape the code that runs in production.

## Consequences
- Nothing nests, and what happens together is visible in one function.
- Two transactions that change one game never run at once. The second waits for the
  first, then meets the version check.
- A test of code that commits needs a database of its own, since it
  cannot run inside a transaction of the test's.
- An announcement can be lost. Each stream also checks the game's version
  after a silence, so a lost one delays an update and loses nothing.
