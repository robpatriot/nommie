# Live state in the page

How the page keeps a game, the user's waiting games and the lobby's lists
current over the API's streams, and what it shows when it cannot. The code is in
`web/src/live`. What the server sends on each stream is in
`docs/live-updates.md`; the rest of the app is in `docs/web-app.md`.

## Live objects

- **One plain object per stream, created outside React,** owns the
  connection and the latest state. Components subscribe to it with
  `useSyncExternalStore`; no component opens a stream.
  - `watchGame(api, gameId, deps)` keeps one game over `WatchGame`. Its
    state is `loading`, `ready` with the latest snapshot, `deleted`,
    `notFound` or `locked`: the viewer must give the game's code first.
    `locked` closes the stream, and `reopen` opens another, from no version.
  - `createLiveUser(api, deps, onAccount)` keeps the games waiting on the
    user over `WatchUser`, and hands each `account` message to
    `onAccount`: `createApp` replaces the session's user and the
    settings' server values with it (`docs/settings.md`), while someone
    is signed in. It is made once, and components reach it as
    `useServices().waiting` (`useWaitingGames()`): the ids, the next
    first, empty until the first list and whenever nobody is signed in.
    `createApp` calls its `open` when someone signs in and its `close`,
    which forgets the list and its token, when they are not, so a second
    person on the same page sees nothing of the first's list.
  - `watchLobby(api, deps)` keeps the lobby's three lists over
    `WatchLobby`, or null until the first arrive.
- **The lobby is held through `createLobby`** (`lobby.ts`), reached as
  `useServices().lobby`. `take` opens the stream and `release` closes it
  once nothing holds it, after the task in hand, so React's double mount
  keeps one stream. The lobby page holds it while mounted (`useLobby`,
  `web/src/lobby`). The lists are not kept once it closes: a return shows
  the loading line until the new stream's first lists.
- **Games are opened through the registry** `createGames` (`games.ts`),
  which `createApp` makes and components reach as `useServices().games`.
  It holds one `LiveGame` for each game id, however many components use
  it: `take` opens it if need be, and `release` closes it once nothing
  uses it, after the work in hand. React's development double mount
  releases and takes a game again within one task, so it keeps the stream
  rather than opening a second. Components use `useDisplayed(gameId)`
  (`web/src/game/useGame.ts`), which takes the game while it is mounted.
- Only the server writes this state. A snapshot replaces the game only if
  its version is higher than the one held; a list replaces the one held
  whenever it arrives.
- **A locked game's code** is given through `createEntry` (`entry.ts`), held
  by the registry beside the game, and reopens the stream when it is right.
  It is outside React so that the code of an address is given once, whatever
  mounts twice. Components reach it with `useEntry(gameId, offered)`.
- `games.ready(gameId)` resolves with the first snapshot of a game being
  used, with `"locked"`, or with null once it is found to be deleted or missing, or is
  closed. The lobby's actions wait on it (`docs/lobby.md`).
- `close()` closes the stream and stops every retry. The game and the
  session are the only final states: a deleted, missing or locked game, and being
  signed out or refused as too old (`CLIENT_TOO_OLD`), which the session
  reacts to (`docs/web-app.md`).

## A pending move

A player's own bid, trump or card is shown at once, before the server
confirms it. It is never written into the game: `createMoves`
(`pendingMove.ts`) holds it beside the game, the registry keeps the two
together, and the table draws the game with the move laid on top
(`docs/game-room.md`). Nothing is edited locally, so nothing is rolled back.

- **One move at a time.** `send` records the move with the version of the
  game it was made on and calls the server with that version. A second
  move is ignored while one is pending.
- **It is dropped when the game moves past that version.** The version
  rises by one with each change, so the game then holds the move or has
  refused it. Until then the move is laid over whatever the server sends.
- **A refusal drops it and raises a toast.** A version conflict on a
  repeated attempt raises none: the first attempt usually landed, and the
  game shows what is true. Being signed out is left to the session.
- **A failure that waiting may cure keeps it.** It is sent again exactly as
  first sent, with the same version, by the back-off below, and reports to
  the indicator while it waits. It is not sent again once the game has
  moved on. The call in flight is left to finish, since its answer may be
  a refusal to report.
- **A move the server has not answered for `SENDING_DELAY_MS`** (1 s) is
  marked `sending` until it answers. A card or a bid marked so is drawn
  faint (`docs/game-room.md`).
- Components reach it with `useMoves(gameId)` (`web/src/game/useGame.ts`).

## A room action

Taking a seat, marking ready, adding or removing an AI player, removing a
player, starting, renaming, leaving, taking a seat back and deleting are
room actions: `createRoomActions` (`roomActions.ts`), held by the registry
beside the moves. They are deliberate and rare, so unlike a move they are
neither laid over the game nor sent again.

- **One action at a time.** `run` calls the server with the latest version
  held, during a hold too, and resolves whether the call succeeded. A
  second action is not started while one is in hand.
- **A failure ends it at once** with an error toast, a version conflict
  included: the person confirmed it against a state that has changed.
  Being signed out is left to the session.
- **A success keeps it in hand** until the game shows a version at or past
  the one the server answered, or is gone, so its button is never live
  again over the state it changed. `DeleteGame`, and a `LeaveGame` that
  deleted the game, answer no version and end at once.
- **A game deleted under the viewer** raises the notice that says so, by
  the name of the last snapshot held, unless the viewer's own leave or
  delete removed it. The registry raises it, once for each game it holds,
  however often a component mounts.
- Components reach it with `useActions(gameId)` (`web/src/game/useGame.ts`).

## The displayed moment

What the page shows of a game is not always its latest state: a trick
that has just completed is held on the table for a pause first
(`docs/game-room.md` says when and what it shows). `createDisplay`
(`display.ts`) works this out from snapshots alone, since the stream may
skip versions. The registry makes one with each game and closes it with
the game.

- It subscribes to the game and holds the latest state and the hold in
  progress, if any. `Hold` keeps the snapshot that started it (`from`,
  holding the trick shown) and the one the page was up to date on
  (`before`).
- On a new state with no hold running, it reads the pauses in force, and
  `holdFor(before, next, pauses)`, a pure function, says whether one
  starts; if so a timer of the pause's
  length starts on the clock of `LiveDeps`, so tests drive it with the
  fake clock. A state that arrives during a hold changes only the latest.
  A state that is not `ready` ends any hold.
- `endHold` ends it at once. The registry's `send` calls it before a move
  is sent, so the move is drawn on the latest state.
- `get` returns the same object until something changes, as
  `useSyncExternalStore` requires.
- The pauses come from the settings: `createGames` takes a function that
  returns those in force. `DEFAULT_PAUSES` is for tests that build a
  display or the registry directly.

## Keeping a stream open

`startLiveStream` (`liveStream.ts`) is the one loop every live object uses. It
never gives up.

- **The page decides a stream is dead,** not the browser. A new stream
  that sends nothing for `FIRST_MESSAGE_LIMIT_MS` (12 s) is torn down: the
  server sends every stream's first message at once
  ([live-updates.md](live-updates.md)), so the path is dead. From its first
  message on, a stream that sends nothing for `SILENCE_LIMIT_MS` (25 s, two
  missed heartbeats and a margin) is torn down. Any message starts the time
  again. Either teardown is reported as `NETWORK_ERROR`.
- **A stream torn down for silence is opened again at once,** and the
  back-off is left as it was: the silence was itself the wait, longer than
  the back-off's cap. The 12 s is above the 10 s after which Chromium checks
  an HTTP/2 connection before using it, so the attempt after a silent one
  makes the browser find a dead connection and drop it.
- **Every new stream asks for what was missed:** the game's stream sends the
  version held, and the user's and the lobby's the token held.
- **A heartbeat that is ahead of what is held** means something was missed:
  the stream is closed and another opened at once.
- **A stream the server ends cleanly is opened again at once:** the server
  is stopping, or the session the stream was opened with has ended. The new
  request carries the cookie the browser holds by then: refused, the page
  shows sign-in; accepted, because the browser has a newer session, it
  carries on with sign-in never shown. One that ended before its first message waits by the
  back-off instead, so a server closing every stream cannot cause a tight
  loop.
- **After any other failure it waits by the back-off** and tries again.
- **A reconnect** is a stream's first message on any attempt after its
  first. It is reported to `LiveDeps.reconnected`, which checks whether a
  different page has been published (`docs/web-app.md`, "A newer page").
  Start-up's retries and a paged list's are not reconnects.

## The back-off

All in `timings.ts` and `backoff.ts`, used by the streams, by start-up and
by the requests of the paged lists (`docs/web-app.md`, "Paged lists") alike, with the two
silence limits beside them:

| Constant                 | Value  | Meaning                                                       |
| ------------------------ | ------ | ------------------------------------------------------------- |
| `SILENCE_LIMIT_MS`       | 25 s   | Silence after a message before a stream is torn down.         |
| `FIRST_MESSAGE_LIMIT_MS` | 12 s   | Silence before a new stream's first message tears it down.    |
| `FIRST_RETRY_MS`         | 500 ms | The first wait after a failure.                               |
| `RETRY_CAP_MS`           | 10 s   | Each wait doubles up to this.                                 |
| `RETRY_JITTER`           | ¼      | Each wait is moved at random by up to this share, either way. |
| `INDICATOR_DELAY_MS`     | 2 s    | How long a connection is down before the indicator shows.     |

- The wait starts again from the first only when a new stream delivers its
  first message, so a stream that opens and dies at once keeps backing off.
- `RATE_LIMITED` waits for its `retry_after` if that is longer.
- The tab becoming visible, or the browser saying it is online, ends a wait
  at once. It only speeds a retry up, and never cuts short a `retry_after`:
  one during it ends the wait when it runs out.

## The reconnecting indicator

- Each stream, start-up while it retries, and a request of a paged list
  while it retries, reports to `connectivity` whether it works. The indicator shows while any of them has not worked
  for `INDICATOR_DELAY_MS`, and clears itself when they all work again. A
  server restarting for a deploy therefore shows nothing.
- It sits in the toasts' corner, below them. **A stream's failure raises no
  toast:** the indicator reports it. A "Details" button unfolds the latest
  failure's message and trace id, as `ErrorDetails` shows them; the id
  changes as each retry fails.

## Testing

Every live object takes its clock, jitter, wake-ups and `reconnected` as
`LiveDeps`, so tests replace them, and the server, and nothing else. A test
that builds `LiveDeps` by hand passes a `reconnected` that does nothing.

- `createFakeClock()` (`web/src/test/fakeClock.ts`) moves only when a test
  calls `advance(ms)`, which fires each timer that falls due and lets the
  work it starts run. Its `now()` starts at `FAKE_CLOCK_START_MS`.
  `createFakeWake()` fires a wake-up on `fire()`.
  `renderApp` passes both, with no jitter, and returns them.
- `driveStreams()` (`web/src/test/drivenStreams.ts`) is a handler for the
  fake server whose streams stay open and silent until the test sends,
  fails or ends the latest one. `requests` lists what each was opened with.
  `emptyLobby` answers `WatchLobby` with empty lists at once: a test that
  opens the app at `/` needs a lobby handler, or the stream is refused,
  retried, and the reconnecting indicator shows. It needs a
  `ListFinishedGames` handler too, for the same reason: `noFinishedGames`
  (`web/src/test/finishedGames.ts`).
- The fake server's `dropStreams()` fails every open stream as a dropped
  network does; with `offline` it makes an outage.
- The scenarios with moves (a reconnect on the viewer's turn, a move made
  while offline, an answer lost after the move landed) are in
  `web/src/game/moves.test.tsx`.
- No test here waits on real time.

### In a real browser

Three tests in `web/e2e/networkFaults.spec.ts` check against local staging
what a fake cannot show: how Chromium treats a connection that died
without a word, and whether the page then recovers unaided. Each plays a
game of two people and two AI players and cuts one person's path while
the other plays on:

- a connection that goes silent and stays open, then the turn arriving;
  all on real time;
- a long outage that fails fast, with the other person's moves missed and
  the turn arriving during it;
- a bid made while the network is silent, delivered once it returns.

The cut person's Chromium reaches Caddy through a TCP forwarder in the
test (`web/e2e/forwarder.ts`), by a host-resolver rule for
`localhost:8443`. It has three faults: `strand` silences the connections
open now and lets later ones pass, `silence` silences every connection,
and `refuse` closes every connection and each new one. `restore` lets new
connections pass. A connection once silenced never carries another byte,
so recovery is the work of the page and the browser alone.

The second and third tests pass the cut person's page clock forward with
Playwright's clock, a second at a time, while the path is cut and once
after it returns; the browser's own handling of a dead connection is still
waited for in real time. Their limits are sums of `SILENCE_LIMIT_MS`,
`FIRST_MESSAGE_LIMIT_MS`, the retry waits and `INDICATOR_DELAY_MS`, so a
change to a timing may need a limit there changed. Playwright's clock moves
the page's time and not the browser's, so a page limit passed in a jump
does not bring Chromium's check of a dead connection any nearer.
