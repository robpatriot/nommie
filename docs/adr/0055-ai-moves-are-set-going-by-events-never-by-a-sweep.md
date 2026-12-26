# 55. AI moves are set going by events, never by a sweep

Status: accepted, on 2026-12-18; amended on 2026-12-19
and 2026-12-26

## Context
Nobody calls for an AI player's move, so the server must notice that one
is due and make it. Server processes hold no state (record 25), several
may run against one database, and any of them may stop between a change
and the AI move that should follow it: at a deploy, a restart or a crash.
The hand-over can also be lost while the change stands without a server
stopping: a call whose three seconds run out while its commit is in flight
answers with an error, though the commit lands, and hands nothing over.
Every change to a game is one transaction (record 11), and every action
carries the game's version (record 12). AI players move at once, with no
pause for thought: a delay would only slow the game.

## Decision
- **Each AI move is a change of its own:** one transaction, after the
  change before it has committed, never inside a human's call.
- **Four events set a game going, and nothing else does:** a change that
  leaves an AI to act, a stream of the game opening while one is to act,
  an open stream's check after ten seconds in which it sent nothing while
  one is to act, and a server starting, which attempts once every started
  game with an AI in a seat. The game service says with every change and
  every view whether an AI is due, from the state already loaded.
- **An open stream hands a game over at its silence check once for each
  version,** counting its opening. AI players move at once, so a game
  silent for ten seconds at an AI's turn was left behind, whatever lost
  the hand-over. The stream remembers whether an AI was to act from its own
  reads of the version it holds, so the check stays a read of the version
  alone, and it remembers the version it last handed over, in memory, so
  that a move that keeps failing does not gain a task from every stream
  every ten seconds.
- **A process plays a game in one task at a time, and drops no hand-over
  while the server runs.**
  It lists the games it is playing. A hand-over of a listed game marks it, the
  start of each read clears the mark, and a task about to end that finds the
  mark reads the game again. Looking for the mark and leaving the list are
  one step under a mutex, so none falls between them. AI moves queue for a
  limited number of places, and a silent stream hands its game over again, so
  without the list a backlog would lengthen itself. A game marked as the
  server stops is left to the next server to start.
- **Two processes may attempt one game,** and it is harmless: a move is
  stored only at the version it was chosen from (record 11).
- **An outage is retried until the server stops; a fault is not retried.**
  The game then waits for the next start or the next person to open it,
  except that a stream already open on the game, sent the version at which
  the fault arose without opening at it, hands it over once more at its
  next silence check.
- **A page may see any committed state of a run of AI moves,** as one
  snapshot or several, and adds no step between the cards.

## Alternatives rejected
- **A periodic sweep** for games with an AI to act: a query every few
  seconds, forever, out of proportion to a failure that arises around
  restarts. The start-up check is the same query, run once.
- **Committing a run of AI moves in one transaction,** so that a page
  sees each move: it gives up one move to a transaction.
- **Handing over at a stream's silence check only when that check finds
  an unannounced change:** a stream can learn of an unannounced change
  another way, when a server's listening connection is replaced and every
  watcher reads the game again. Its next check then finds nothing new, and
  the AI is never started. A database in trouble is when that happens.
- **Handing over at every snapshot that shows an AI to act:** it adds a
  transaction for each watcher to every ordinary human move, competing
  with the runner for the game's lock, to save ten seconds in a rare
  failure.
- **The handler handing the game over, or announcing, when its call times
  out:** faster, but it does nothing for a server that ends outright,
  touches every handler, and cannot know whom the change kept waiting or
  whether it altered the lobby.
- **Finding out after a timeout whether the commit landed:** the check
  needs time the call has spent, against a database that has just been
  slow, and can itself time out, so a fallback is needed regardless.
- **Giving up after some retries of an outage:** it would strand a game
  nobody is watching until the next start, to save one attempt every five
  seconds.
- **No list of the games being played,** every hand-over getting a task: it
  is simpler, and harmless while attempts are few, but duplicates take places
  from other games once moves queue.
- **A delay on the page between the cards of a run:** on every trick it
  would soon annoy, as a pause for thought would.

## Consequences
- A task's log lines keep the trace id of the hand-over that began it. That
  of a hand-over it absorbed is not logged.
- A game stranded by a lost hand-over recovers within ten seconds when
  someone is watching it, and otherwise at the next start or when someone
  opens it, with no background load meanwhile: the stream's check was
  already made.
- A server ended outright, never replaced, leaves its games waiting until
  someone watches or opens them. On one host that restarts its containers this does
  not arise. If servers are ever removed abruptly at scale, the start-up
  check becomes a periodic sweep.
- A run of AI moves may reach a page all at once; the order of play shows
  in how the trick's cards are stacked.
