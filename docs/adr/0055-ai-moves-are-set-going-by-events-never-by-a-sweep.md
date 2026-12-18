# 55. AI moves are set going by events, never by a sweep

Status: accepted, on 2026-12-18

## Context
Nobody calls for an AI player's move, so the server must notice that one
is due and make it. Server processes hold no state (record 25), several
may run against one database, and any of them may stop between a change
and the AI move that should follow it: at a deploy, a restart or a crash.
Every change to a game is one transaction (record 11), and every action
carries the game's version (record 12). AI players move at once, with no
pause for thought: a delay would only slow the game.

## Decision
- **Each AI move is a change of its own:** one transaction, after the
  change before it has committed, never inside a human's call.
- **Three events set a game going, and nothing else does:** a change that
  leaves an AI to act, a stream of the game opening while one is to act,
  and a server starting, which attempts once every started game with an AI
  in a seat. The game service says with every change and every view
  whether an AI is due, from the state already loaded.
- **No record of the games being played.** Two attempts on one game, in
  one process or in two, are harmless: each takes the game's lock and makes
  the move then due, or none.
- **An outage is retried until the server stops; a fault is not retried.**
  The game then waits for the next start or the next person to open it.
- **A page may see any committed state of a run of AI moves,** as one
  snapshot or several, and adds no step between the cards.

## Alternatives rejected
- **A periodic sweep** for games with an AI to act: a query every few
  seconds, forever, out of proportion to a failure that arises around
  restarts. The start-up check is the same query, run once.
- **Committing a run of AI moves in one transaction,** so that a page
  sees each move: it gives up one move to a transaction.
- **Giving up after some retries of an outage:** it would strand a game
  nobody is watching until the next start, to save one attempt every five
  seconds.
- **A table of the games being played,** to avoid duplicate attempts: it
  is state held in the process, and a trigger arriving as a task ends could
  be dropped.
- **A delay on the page between the cards of a run:** on every trick it
  would soon annoy, as a pause for thought would.

## Consequences
- A game stranded by a stopped server recovers at the next start or when
  someone opens it, with no background load meanwhile.
- A server ended outright, never replaced, leaves its games waiting until
  someone opens them. On one host that restarts its containers this does
  not arise. If servers are ever removed abruptly at scale, the start-up
  check becomes a periodic sweep.
- A run of AI moves may reach a page all at once; the order of play shows
  in how the trick's cards are stacked.
