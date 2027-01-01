# Live updates

How a change to a game or to a person's account reaches every page it
matters to, and what happens when a session ends or a server stops. The code
is `internal/notify`, which carries the announcements;
`internal/gamestream`, `internal/userstream` and `internal/lobbystream`,
which decide what each stream sends; `internal/liveness`, whose loop they
share and which decides when; and `internal/api`, which writes the messages.
Each package's comments describe it; the messages are defined in
`proto/nommie/v1/`.

## The shape of it

- A page holds `WatchUser` open whatever it shows, and beside it `WatchGame`
  or `WatchLobby`.
- A server that commits a change announces "this game changed", or "this
  user changed", through the database to every server process, itself
  included. Each process wakes its own streams, and each stream reads what
  it needs from the database and sends the whole state.
- An announcement carries nothing of the change, so one lost loses nothing:
  every stream also checks for itself after ten seconds of silence, and every
  stream is woken when the listening connection has been replaced. Nothing
  may depend on an announcement arriving.
- **It is made after the commit,** by the handler or by the runner of AI
  moves, and only when something changed. One that fails is logged and fails
  nothing. The end of a session alone is announced inside its transaction.
- **The streams' reads, AI moves and calls share one pool of connections.**
  Reads by streams and by AI moves are each limited, so that some connections
  are always left to calls (`cmd/server/main.go` has the numbers). The
  look-up of a session as a stream opens, and the check of open streams'
  sessions, are outside that limit, since they must not wait for the streams
  they may refuse or end.
- **Whether a change concerns the lobby** is decided by the game service: a
  change to who is at the table, the start, a leave, a deletion, a rename,
  a game created, and the move that ends a game. A bid, a trump, any other
  card and a ready mark do not.

## What every stream keeps to

These are the rules the streams' tests are written from. Those that
`liveness.Follow` decides are tested on it alone: the watch that comes first
and always ends, when the 10 seconds run, and how a stream ends. The time a
read has is tested on `liveness.Read`. Each stream is tested for what it
decides: what it sends, whether it tells `Follow` truly that it sent
something, and that each of its reads goes through `liveness.Read`. That each
passes on its caller's context and the server's stop is tested in
`internal/api`, over all three.

- Announcements are watched for before the first read, so a change that
  commits between the two is not missed.
- **Its first message is sent as soon as it opens.** The page relies on
  this: a new stream silent for 12 seconds is taken as a dead path
  (`web/src/live/timings.ts`).
- The caller says what it holds, a version or a token. When that is still
  current the stream sends a heartbeat and nothing more until a change.
- After an announcement it reads, and sends only if what it read differs
  from what the caller holds. A wake-up is not a change.
- After 10 seconds in which it sent nothing it looks for itself, and sends
  the change it finds or else a heartbeat. Only a message starts the 10
  seconds again. A lobby stream leaves the looking to its hub and only sends
  the heartbeat.
- Each read has three seconds, the wait for its turn included. A read that
  fails ends the stream with the error a call would answer,
  `SERVICE_UNAVAILABLE` or `TIMEOUT`, and the page connects again.
- **A stream the server ends without an error is to be opened again at
  once:** the server is stopping, or the stream's session has ended. The one
  exception is a game's stream after `deleted`.

## The game stream

- The versions it sends never go down, and no snapshot repeats the version
  before.
- A locked game the caller may not view ends it with `GAME_LOCKED`, at its
  opening or when the host removes the caller.
- When an AI player is to act as it opens, or at its check after a silence,
  it has that move made, once for each version (`internal/aiturns`).

## The user stream

Its first message is always the account, which has no token; the second is
the list of waiting games, or a heartbeat.

### When a game waits on someone

- A started game waits on the human whose bid, choice of trump or card is
  due. It waits on nobody while an AI player is to act, and that includes
  an AI playing for a human who left.
- A game that has not started waits on nobody, whoever has yet to say they
  are ready or to start it. So it is never in the list.
- A finished game waits on nobody.

The engine decides this (`engine.WaitingOn`). Storage writes it on each
seat's row with every change, with the time the wait began, and the list is
read from those rows. A wait that continues across a change keeps its time.

**The list** has no cap and includes the game a page may be showing. Games in
which another human is playing come first, then the game that has waited
longest, then the lower id.

**Who is woken:** everyone the game was waiting on before the change or is
waiting on after it. A change to a game's table can alter the order of a list
without altering who is waited on, and the same rule covers it.

## The lobby stream

- One hub in each process (`lobbystream.Hub`) reads the games for all its
  lobby streams, in one statement, and each stream divides that read for its
  own caller. Reads for a change begin at least a second apart, and after ten
  seconds without one the hub reads anyway. With no lobby stream it reads
  nothing.
- **The games to join and the games to watch are each the newest 200 at
  most** (`lobbystream.MaxListed`). The totals count every game. The caller's
  own games are bounded by the limit on live games (`docs/lobby.md`).
- An entry says nothing of how play stands, so a move changes no list.
- When a read fails, every lobby stream of the process ends with its error.

## A round's last trick

A snapshot of a started game carries `last_trick`: the final trick of the
round completed most recently, with its four cards, its leader and its
winner. It is unset until a round has been completed.

- The state of a round ends with its last card: the next snapshot is the
  next round's bidding, or the final scores. Without `last_trick` a page
  could never show how the round ended.
- It stays until the next round is completed and then holds that round's.
  It is there in every phase of a started game, the finished one included.
- Its cards are public. They say nothing about the hands of the round now
  being played, in which the same cards are dealt again.

## When a session ends

Every open stream of a session ends soon after the session does.
`internal/openstreams` holds the one list of the streams a process has open,
from which the limits on open streams are counted too.

- **A session is looked at** when the end of one of its user's sessions is
  announced, when a stream of it joins the list, and every five minutes. The
  look at joining catches a session that ended after the request was
  authenticated; the five-minute one, a lost announcement, or a session that
  ran out by itself, which nothing announces.
- **Whether it has ended** is decided by the rule a request is judged by
  (`docs/sign-in.md`, "Sessions"). Neither an open stream nor a look is a use
  of the session.
- **A look that fails ends no stream:** the session may well be valid. It is
  made again ten seconds later.
- **The stream ends without an error.** The page opens it again with the
  cookie the browser holds by then, and that answer says whether the browser
  is signed in. An error would be wrong for a browser that has signed in
  again in another tab.

## Stopping a server

When told to stop, the server first ends every open stream, cleanly, then
lets the calls in progress finish, then waits for the AI moves in hand
(`internal/aiturns`), all within ten seconds.

- The HTTP server's own shutdown waits for open requests and ends none, so
  streams are ended first. A page then connects again at once, and does not
  wait to miss a heartbeat.
- A stream opened once the server has begun to stop is answered
  `SERVICE_UNAVAILABLE`, so that its page waits before trying again.
- A stream that is stuck sending to a caller that has stopped reading
  without closing is not ended. The server then exits at the ten seconds
  with an error.
