# AI turns

How the move of an AI player comes to be made. Nobody calls for it, so the
server must notice that one is due and make it. The code is
`internal/aiturns`, which decides when a move is attempted;
`internal/gameservice` reads the game for it and stores it, and
`internal/ai` chooses it (`TakeTurn`). How the move reaches the pages showing the game is in
`docs/live-updates.md`.

## The shape of it

- **An AI player moves as soon as its turn comes.** There is no pause for
  thought. While the next to act is an AI, the moves follow one another as
  fast as they are chosen and stored, within the limits below.
- **Each AI move is a change of its own:** one transaction, one step of the
  game's version, one announcement. It is never part of the call of the
  human who moved before it; that call answers without waiting.
- **Nothing searches for work.** The game service says, with every change
  and every view of a game, whether the move now due is an AI's
  (`AIDue`). Whoever holds that answer hands the game to the runner. No
  query looks for games to play, and no timer is added for it: the one
  timed occasion is the check a stream already makes after a silence.
- **A page may see any committed state.** Several AI moves made within
  milliseconds may reach a page as one snapshot or as several. Each is a
  real state of the game.

## What sets a game going

`aiturns.Runner` is given a game on four occasions.

| When | Who hands it over |
|---|---|
| A change commits that leaves an AI to act: a move, the start of a game, a human leaving a started game | The handler of the call, after announcing the change |
| A stream of the game opens and an AI is to act | The stream, from the game it read to send first |
| A stream of the game checks it after 10 seconds in which it sent nothing, and an AI is to act | The stream, once for each version |
| The server starts | The server, once, for every started game with an AI player in a seat |

- The first is the ordinary one. The others recover a game left waiting
  because the hand-over after a change was lost while the change stands: a
  server stopped or failed between the change and the AI move that should
  have followed, or a call's three seconds ran out while its commit was in
  flight, so that the commit landed but the call answered with an error
  and handed nothing over.
- AI players move at once, so a game silent for ten seconds at an AI's
  turn was left behind, whatever lost the hand-over. A stream hands the
  game over at its silence check when, in its last read of the version it
  holds, an AI was to act, and it has not already handed over that
  version, at its opening or at an earlier check. A new version hands over
  again; the same version never does. An announcement never hands over.
- Whether an AI is to act is remembered from the stream's own reads: the
  silence check reads only the version when nothing has changed, and the
  answer depends on the game's state alone.
- The list read at start-up names the games in which an AI's move *may* be
  due. Whose turn it is depends on the rules of play, so no query asks; the
  runner attempts each game and the attempt finds out.
- The games listed at start-up are played one at a time, in the background.
  The server serves meanwhile.

## Playing a game

Handed a game, the runner starts a task for it and returns at once. The
task repeats an attempt at one move:

1. **Read** the game and its version, with no lock (`ReadAITurn`). If no AI
   is to act, stop.
2. **Choose** the move (`ChooseAIMove`), with no connection and no lock held,
   however long the player thinks.
3. **Store** it (`StoreAIMove`): lock the game and compare its version with
   the one read. If they are equal, store the move and announce it. If not,
   the move is dropped and the task goes back to the read at once.
4. If the change says another AI is due, go again. Otherwise stop.

- **The version settles every race.** Every change moves it on, so an equal
  version means the game the move was chosen from. While an AI chooses, a
  person may leave or take their seat back, and another process may make the
  same move: whichever is stored first stands, and no move is made twice.
- **A process plays a game in one task at a time.** The runner lists the
  games it is playing. A game on the list that is handed over again gets no
  second task: it is marked, and the task reads it once more before it ends,
  unless a read begun since has served. So a hand-over is lost only as the
  server stops, and the next to start picks the game up. `Recover` reaching a
  listed game marks it in the same way and goes on. The list is the process's
  own and only saves work.
- A game deleted meanwhile ends its task quietly.
- A move's log lines carry the trace id of the call whose hand-over began
  the task.
- A fault in an AI player does not reach the runner: a legal move is played
  in its place and the fault is logged.

## The limits

Each server process limits what its AI players use at once, over all its
games (`cmd/server/main.go`):

| Limit | At most | Why |
|---|---|---|
| Games being read, or having a move stored and announced | 2 | Each uses a connection of the pool, which calls and streams share (`docs/live-updates.md`) |
| Moves being chosen | 2 | Each keeps a processor busy |

- A task takes a place for one step and gives it back, and places go in order
  of arrival. Games so take turns, and a long run of AI moves in one does not
  hold up the rest.
- Waiting for a place has no time limit and is no failure.
- A task waiting to try again after an outage holds no place.

## When an attempt fails

- **Each read and each store has three seconds of its own,** from when it has
  its place, and so has each announcement. A choice has no time limit: its
  work is bounded by counting it.
- **An attempt that could not use the database is made again, from its read:** the
  connection was refused or lost, or the three seconds ran out. The task
  waits first, 100 ms after the first failure and twice as long after each
  further one, up to 5 seconds. It keeps trying until the server stops. A
  move stored puts the wait back to 100 ms. Of failures with no move stored
  between them, the first is logged as a warning and the rest are not.
- **Any other failure is a fault.** It is logged as an error and the task
  ends with no further attempt, unless the game was handed over since its
  last read began. The game waits until someone opens it or a
  server starts, except that a stream open on the game that was sent the
  version at which the fault arose, and did not open at it, hands it over
  once more at its next silence check, and the fault is logged again.
- An announcement that fails is logged and fails nothing: the move stands,
  and the task goes on to the next.
- The list read at start-up follows the same rules: read again after an
  outage, given up after a fault. A fault in one game of the list ends that
  game's turn only; the games after it are still attempted.

## Stopping a server

The runner is stopped after the calls in progress have finished
(`docs/live-updates.md`).

- No further step is begun, and a task waiting for a place or to try again
  gives up.
- A move being stored is stored and announced, and the server waits for it,
  within the ten seconds the whole shutdown has.
- A move being chosen is dropped. The next server to start reads the same
  game and chooses the same move.
- A game handed over after the stop is left alone.
- A game left with an AI to act is picked up by the next server to start.

## What can leave a game waiting

A server ended outright while an AI is to act, where no server starts after
it, nobody is watching the game and nobody opens it. On one host that restarts its containers this
does not arise.
