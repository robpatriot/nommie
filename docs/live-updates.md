# Live updates

How a change to a game or to a person's account reaches every page it
matters to: the announcement
between server processes, the game stream, the user stream, the lobby
stream, and what happens when a session ends or a server stops. The code is `internal/notify`,
which carries the announcements; `internal/gamestream`,
`internal/userstream` and `internal/lobbystream`, which decide what a stream
sends and when, with `internal/liveness` for what they share; and
`internal/api`, which turns that into the API's messages. The
definitions are in `proto/nommie/v1/`. The rest of the API is in
`docs/api.md`.

## The shape of it

- A page holds one stream open on its user's account and the games waiting
  on them, `WatchUser`, whatever it shows. Beside it, it holds one on the game it
  shows, `WatchGame`, or on the lobby's lists, `WatchLobby`, when it shows
  the lobby.
- The stream sends the whole game, as its caller may see it, after every
  change. It sends nothing about what happened: a page shows the state it
  was sent, and every snapshot replaces the one before.
- A server that commits a change announces "this game changed" to every
  server process. Each wakes its own streams of that game, and each stream
  reads the game from the database and sends it. The user streams of the
  people the game was or is waiting on are woken by the same announcement,
  and so is each process's lobby when the change may alter its lists. A
  change to an account is announced as "this user changed", which wakes
  that user's streams.
- The database is the only source of the game. An announcement carries
  nothing of it, so a lost one loses nothing: every stream also checks for
  itself after ten seconds of silence.
- **The streams' reads use part of the pool of connections and no more.** One
  change may wake any number of streams, and calls draw on the same pool, so
  every read a stream makes first takes one of the process's permits
  (`liveness.Permits`), of which there are fewer than connections. Many
  streams at once then wait for each other, and a call never waits behind
  all of them. AI moves have a limit of their own (`internal/aiturns`), and
  the two together leave some connections to calls. The wait counts towards the read's three seconds: a stream
  that runs out of them ends, and its page connects again.
- A read cut short part-way through its query gives its permit back at once,
  but the pool counts its connection until the driver has closed it, which
  takes up to 15 seconds when the database does not answer. For that time
  streams may hold more connections than there are permits. This is accepted:
  a call's own queries would be stuck then too.
- Two reads take no permit: the look-up of the session as a stream opens,
  which is part of the call, and the check of open streams' sessions, which
  uses one connection at most and must not wait for the streams it may end.

## Announcements

`notify.Postgres` uses the database's `LISTEN` and `NOTIFY`, so several
server processes hear each other with nothing else to run.

- **An announcement is a game's id, the ids of the users it was waiting
  on before the change or is waiting on after it, and a mark saying
  whether the change may alter the lobby's lists.** An announcement that a
  user's account changed names that user and no game, with the lobby's
  mark for a change of display name, which the lists show. One that names
  no game, no user and no lobby mark is malformed, and logged. Either says
  who should look again and never what changed: it holds no version and no
  state. It goes to every process alike, so it could carry nothing that one
  player may not see.
- **The lobby's mark is set by the game service** for a change to who is
  at the table, including the start and a leave; for a deletion; for a
  rename; and for the move that ends a game. A bid, a choice of trump or a card that does
  not end the game is not marked, and nor is a ready mark, which the lists
  do not show. Creating a game is announced with the mark alone.
- **It is made after the commit,** by the handler of the call that changed
  the game or the account, or by the runner that made an AI player's move
  (`internal/aiturns`), and only when something changed. A failure to announce is
  logged and fails nothing: the change stands. The announcement is made
  even if the caller has gone, within three seconds of its own.
- **Every announcement goes through the database,** to the process that made
  it as to the others. There is one path, whatever the number of processes.
- **Who watches which game or user is held in memory by the process
  holding the stream** and nowhere else. No process knows another's streams. When a stream ends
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

**The end of a session is announced differently** (`notify.SessionsEnded`):

- It names the user and nothing else, so that no session's hash goes to
  every process. Each process looks at that user's sessions on its own list
  ("When a session ends").
- It is made in the transaction that deletes the session. Postgres delivers
  it as the transaction commits, so neither happens without the other.
- It has a channel of its own, `session_ended`, heard by the same
  connection. A process of a version that does not know it hears nothing,
  where a payload it could not read would be logged as an error.
- The users announced are kept until they are taken, so several announced
  at once are all looked at.

## The game stream

`WatchGame(game_id, last_version)` is a server stream. Anyone signed in may
watch a game that is not locked, and whoever may view a locked one may watch
it (`docs/api.md`, "Locked games"). A watcher is sent what `GetGame` would return them: only a caller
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
- **The first message is sent as soon as the stream opens,** within the
  three seconds of its read. The page relies on this: a new stream that
  sends nothing for 12 seconds is taken as a dead path and torn down
  (`docs/live-state.md`). The user and lobby streams do the same.
- A game that does not exist is answered `GAME_NOT_FOUND`, as an error.
- A locked game the caller may not view is answered `GAME_LOCKED`. An open
  stream ends with it too, when the host removes its caller: the removal
  wakes the stream, and its next read is refused.

- When the game it read shows an AI player to act, the stream has that move
  made (`internal/aiturns`). It does not wait for it.

**While open**

- After an announcement, the stream reads the game and sends a snapshot if
  the game is past the version the caller holds. Otherwise it sends
  nothing.
- After 10 seconds in which it sent nothing, the stream reads the game's
  version. If the game has moved on, it sends the snapshot: this is what
  covers a lost announcement. If not, it sends a heartbeat. Any message
  starts the 10 seconds again.
- After that check's message, when an AI player is to act in the version
  the stream holds and the stream has not had that version's move made
  before, it has the move made (`internal/aiturns`). It does not wait for
  it.
- **The versions a stream sends never go down,** and no snapshot repeats the
  version of the one before.
- When the game is found to be gone, by either path, the stream sends
  `deleted` and ends without an error.
- A change that moves no version is not sent. A change of display name is
  one: the new name shows with the next snapshot sent, since every snapshot
  reads the names afresh.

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
  be opened again at once:** the server is stopping, or the stream's session
  has ended.

The request is checked as a unary call's is (`docs/api.md`), and a stream
counts against the rate limit as one call. How many streams a user or a
network address may have open at once is limited too (`docs/api.md`, "Open
streams").

The caller's session is looked up when the stream opens, and the stream
ends with it ("When a session ends").

## The user stream

`WatchUser(last_token)` is a server stream of its caller's account and of
the games waiting on them: the games that cannot go on without them. A page
uses it to keep the person's name and settings current in every tab, to
offer the next game to go to, and to count them.

**When a game waits on someone**

- A started game waits on the human whose bid, choice of trump or card is
  due. It waits on nobody while an AI player is to act, and that includes
  an AI playing for a human who left.
- A game that has not started waits on nobody, whoever has yet to say they
  are ready or to start it. So it is never in the list.
- A finished game waits on nobody.

The engine decides this (`engine.WaitingOn`). Storage writes it on each
seat's row with every change, with the time the wait began, and the list is
read from those rows. A wait that continues across a change keeps its time.

**The list**

- It holds the ids of the games, the first being the one to go to next:
  games in which another human is playing come first, then the game that
  has waited longest, then the lower id.
- It has no cap, and it includes the game a page may be showing.

**Messages**

| Message | Meaning |
|---|---|
| `waiting_games` | The whole list as it now stands, with its token. |
| `heartbeat` | The stream is alive and the list is still the one its token names. |
| `account` | The caller's `User` and `Settings` as they now stand. |

- A token names a list by its content: the same games in the same order
  always have the same token, and it is never empty. A caller compares it
  and sends it back, and reads nothing else from it.
- The first message is always the account, sent as soon as the stream
  opens, as on the game stream; it has no token, being a few bytes. The
  second is the list. When `last_token` names the list as it now stands, it
  is a heartbeat instead, and no list is sent until the list changes. An empty `last_token` means the caller holds nothing, and is
  always sent the list, even an empty one.
- After an announcement that names the caller, the stream reads the list
  and the account, and sends each that differs from the last it sent.
  Otherwise it sends nothing.
- After 10 seconds in which it sent nothing, the stream reads both in the
  same way: this is what covers a lost announcement. If neither has
  changed, it sends a heartbeat. Any message starts the 10 seconds again.
- The heartbeat's token names the list alone: a change to the account
  leaves it as it was.
- The stream watches for announcements before it first reads anything.

**Who is woken.** A change wakes the streams of everyone the game was
waiting on before it or is waiting on after it: for a move, the player who
made it and the human now due. A change to a game's table can alter the
order of a list without altering who is waited on, and the same rule covers
it. Nobody else's list can have changed. A change that leaves a game in
its pregame wakes no user stream, and creating a game is announced for the
lobby alone: nobody can be watching the game yet. A change to an account
wakes that person's streams alone. An admin's grant or revoke of someone's
admin role is a change to that person's account, announced without the
lobby's mark; one that changed nothing is not announced.

Failures of the database, the ways a stream ends, the check of its request,
its rate limit and its session are as for the game stream.

## The lobby stream

`WatchLobby(last_token)` is a server stream of the games not yet started
and the games in progress, divided into three lists for its caller. A page
holds it only while it shows the lobby.

**The lists**

| List | Holds |
|---|---|
| `my_games` | The games the caller is seated in, and the games in progress whose seat they left and may take back. |
| `games_to_join` | The games not yet started in which the caller may take a free seat or an AI player's seat. Each says which, as its game would. |
| `games_to_watch` | The games in progress the caller has no seat in. |

- A game is in one list at most. A game not yet started that four humans
  fill is in no list but its players'.
- Each list is newest first. An entry is the game's id, its name, whether it
  has started, its host, its four seats with the names on them, and when it
  was created, which never changes. It says nothing of how play stands, so
  a move changes no entry.
- **`games_to_join` and `games_to_watch` hold the newest 200 at most**
  (`lobbystream.MaxListed`), so a message stays small however many games
  there are. `my_games` is bounded by the limit on live games
  (`docs/lobby.md`). Three totals count every game: the games to join, the
  games to watch, and the free seats across the games to join.

**One read for every stream**

- Each server process has one hub (`lobbystream.Hub`), which reads the
  games for every lobby stream the process holds: one statement, game and
  seat rows and display names, with no rounds or cards. Each stream divides
  that read for its own caller, in memory.
- The hub reads when an announcement carries the lobby's mark, and after
  ten seconds without a read, which finds a change whose announcement was
  lost. These reads begin at least a second apart, so a burst of changes
  costs one read, and no stream is sent more than one update a second.
- **While the process holds no lobby stream the hub reads nothing,** and
  its ten-second read stops with the last stream.
- **A stream opens at once.** While the hub holds a stream it heeds every
  announcement, so its latest read holds every change but those whose read
  is coming, and a new stream is sent that read straight away, with no
  query; a change on its way follows, as it does for every stream.
- While the hub holds no stream it heeds no announcement, so a read from
  before such a spell is not trusted. A stream that opens with no trusted
  read reads at once, without waiting out the second, or takes the trusted
  read already under way.

**Messages**

| Message | Meaning |
|---|---|
| `lists` | All three lists and the totals as they now stand, with their token. |
| `heartbeat` | The stream is alive and the lists are still the ones the token names. |

- A token names the lists and the totals by their content: the same ones
  always have the same token, so a change to a game the caller is not shown
  leaves it alone unless it moves a total. It is never empty. A caller compares it and sends it back, and
  reads nothing else from it.
- The first message is the lists, or a heartbeat when `last_token` names
  them as they now stand, sent as soon as the stream opens, as on the game
  stream. An empty `last_token` is always sent the lists.
- After each read the stream sends the lists if they differ from the ones
  the caller holds, and otherwise nothing. After 10 seconds in which it
  sent nothing it sends a heartbeat: the hub's own reads are what find a
  change that went unannounced.

**When the database fails.** A read has three seconds, as a stream's always
does. One that fails ends every lobby stream of the process with the error a
call would answer, as a failed read ends any other stream, and each page
connects again. The next stream to open is read for afresh. A read that
panics fails in the same way, and the hub goes on.

**When the server stops,** the hub is stopped only after every stream has
been ended, so a lobby stream ends cleanly, as the others do.

The ways a stream ends, the check of its request, its rate limit and its
session are as for the game stream.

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
- The engine keeps it on the game's state when it scores a round, and the
  loader reads it back from the cards stored for that round.

## When a session ends

Every open stream of a session, of a game, of a user and of the lobby
alike, ends soon after the session does. `internal/openstreams` holds the
one list of the streams a process has open, by session, by user and by
network address, and `openstreams.List.Run` looks at the sessions on it.
The limits on open streams (`docs/api.md`) are counted from the same list.

- **It looks at a session** when the end of one of its user's sessions is
  announced, when a stream of it joins the list, and at every session on
  the list every five minutes and whenever the listener has connected. Each
  look is one query for all the sessions due, and there is none for an empty
  list. The query has three seconds.
- **The look as a stream joins** catches a session that ended after the
  stream's request was authenticated, when the stream was not yet listed
  and nothing would have ended it.
- **The five-minute look** covers an announcement that was lost, and a
  session that ran out by itself, which nothing announces.
- **Whether a session has ended** is decided by the rule a request is judged
  by (`docs/sign-in.md`, "Sessions"). An open stream is not a use of its
  session, and nor is a look.
- **A look that fails ends no stream:** a session that could not be looked
  up may well be valid. The same sessions are looked at again ten seconds
  later, until a look succeeds.
- **The stream ends cleanly,** with no error, and is logged as `stream ended
  with its session`. The page opens it again at once, with the cookie the
  browser holds by then, and the answer to that request says whether the
  browser is signed in (`docs/live-state.md`). An error saying nobody is
  signed in would be wrong for a browser that has signed in again in another
  tab.

## Stopping a server

When told to stop, the server first ends every open stream, cleanly, then
lets the calls in progress finish, then waits for the AI moves in hand
(`internal/aiturns`), all within ten seconds.

- The HTTP server's own shutdown waits for open requests and ends none, so
  streams are ended first. A page then connects again at once, and does not
  wait to miss a heartbeat.
- This goes for every stream, of a game, of a user and of the lobby alike.
- A stream opened once the server has begun to stop is answered
  `SERVICE_UNAVAILABLE`, so that its page waits before trying again.
- A stream that is stuck sending to a caller that has stopped reading
  without closing is not ended. The server then exits at the ten seconds
  with an error.
