# Live updates

How a change to a game reaches every page showing it: the announcement
between server processes, the game stream, and what happens when a server
stops. The code is `internal/notify`, which carries the announcements, and
`internal/gamestream`, which decides what a stream sends and when;
`internal/api/watch.go` turns that into the API's messages. The
definitions are in `proto/nommie/v1/game_service.proto`. The rest of the API
is in `docs/api.md`.

## The shape of it

- A page holds one stream open on the game it shows, `WatchGame`.
- The stream sends the whole game, as its caller may see it, after every
  change. It sends nothing about what happened: a page shows the state it
  was sent, and every snapshot replaces the one before.
- A server that commits a change announces "this game changed" to every
  server process. Each wakes its own streams of that game, and each stream
  reads the game from the database and sends it.
- The database is the only source of the game. An announcement carries
  nothing of it, so a lost one loses nothing: every stream also checks for
  itself after ten seconds of silence.

## Announcements

`notify.Postgres` uses the database's `LISTEN` and `NOTIFY`, so several
server processes hear each other with nothing else to run.

- **An announcement is a game's id.** It holds no version and no state. It
  goes to every process alike, so it could carry nothing that one player may
  not see.
- **It is made after the commit,** by the handler of the call that changed
  the game, or by the runner that made an AI player's move
  (`docs/ai-turns.md`), and only when something changed. A failure to announce is
  logged and fails nothing: the change stands. The announcement is made
  even if the caller has gone, within three seconds of its own.
- **Every announcement goes through the database,** to the process that made
  it as to the others. There is one path, whatever the number of processes.
- **Who watches what is held in memory by the process holding the stream**
  and nowhere else. No process knows another's streams. When a stream ends
  its entry goes with it.
- **Each process holds one connection that listens,** outside the pool. When
  it is lost it is replaced: at once the first time, then after a wait that
  doubles from 100 ms to 5 seconds while it keeps failing. A connection
  that had held for more than 5 seconds is again replaced at once.
- **Whenever the listener connects, every watcher is woken,** because what
  was announced while nothing listened is lost.
- **A wake-up is not a change.** Several changes may wake a watcher once,
  and a watcher may be woken with no change. A watcher reads the game and
  decides.
- Nothing is kept: a process that was not listening never hears what it
  missed. Nothing may depend on an announcement arriving.

The API reaches it through the `api.Notifier` interface, so another carrier
could take its place.

## The game stream

`WatchGame(game_id, last_version)` is a server stream. Anyone signed in may
watch any game, and is sent what `GetGame` would return them: only a caller
playing a seat is sent a hand, and only their own.

A message is one of three:

| Message | Meaning |
|---|---|
| `snapshot` | The whole game as it now stands. |
| `heartbeat` | The stream is alive and the game is still at the version given, which the caller holds. |
| `deleted` | The game is gone. It is the stream's last message. |

**Opening**

- The stream starts watching for announcements before it reads the game, so
  a change that commits between the two is not missed.
- The first message is a snapshot. When `last_version` is the game's
  current version, it is a heartbeat instead, and no snapshot is sent until
  the game changes. Any other `last_version` gets the snapshot; 0 means the
  caller holds nothing.
- A game that does not exist is answered `GAME_NOT_FOUND`, as an error.

- When the game it read shows an AI player to act, the stream has that move
  made (`docs/ai-turns.md`). It does not wait for it.

**While open**

- After an announcement, the stream reads the game and sends a snapshot if
  the game is past the version the caller holds. Otherwise it sends
  nothing.
- After 10 seconds in which it sent nothing, the stream reads the game's
  version. If the game has moved on, it sends the snapshot: this is what
  covers a lost announcement. If not, it sends a heartbeat. Any message
  starts the 10 seconds again.
- **The versions a stream sends never go down,** and no snapshot repeats the
  version of the one before.
- When the game is found to be gone, by either path, the stream sends
  `deleted` and ends without an error.
- A change that moves no version is not sent. A change of display name is
  one.

**When the database fails**

- Every read a stream makes has three seconds, as a unary call has. The
  stream itself has no limit.
- A read that fails ends the stream with the error a call would answer:
  `SERVICE_UNAVAILABLE` when the database could not be reached and `TIMEOUT`
  when the read ran out of its three seconds. The page connects again as it
  does after any failure.

**Ending**

- The caller closes the stream when it is done. This is logged as a
  cancelled call and is no fault. So is a message that could not be sent
  because the caller had gone.
- **A stream the server ends without an error, and without `deleted`, is to
  be opened again at once:** the server is stopping.

The request is checked as a unary call's is (`docs/api.md`), and a stream
counts against the rate limit as one call.

**The caller's session is looked up once, when the stream opens.** A stream
that is open when its session ends, by signing out or by running out, goes
on until its connection closes.

## A round's last trick

A snapshot of a started game carries `last_trick`: the final trick of the
round completed most recently, with its four cards, its leader and its
winner. It is unset until a round has been completed.

- The state of a round ends with its last card: the next snapshot is the
  next round's bidding, or the final scores. Without `last_trick` a page
  could never show how the round ended.
- It stays until the next round is completed and then holds that round's.
  It is there in every phase of a started game, the finished one included,
  and not in an abandoned one.
- Its cards are public. They say nothing about the hands of the round now
  being played, in which the same cards are dealt again.
- The engine keeps it on the game's state when it scores a round, and the
  loader reads it back from the cards stored for that round.

## Stopping a server

When told to stop, the server first ends every open stream, cleanly, then
lets the calls in progress finish, then waits for the AI moves in hand
(`docs/ai-turns.md`), all within ten seconds.

- The HTTP server's own shutdown waits for open requests and ends none, so
  streams are ended first. A page then connects again at once, and does not
  wait to miss a heartbeat.
- A stream opened once the server has begun to stop is answered
  `SERVICE_UNAVAILABLE`, so that its page waits before trying again.
- A stream that is stuck sending to a caller that has stopped reading
  without closing is not ended. The server then exits at the ten seconds
  with an error.
