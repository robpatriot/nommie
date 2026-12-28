# Live state in the page

How the page keeps a game, the user's waiting games and the lobby's lists
current. The code is in `web/src/live`, whose comments describe each part;
what the server sends is in `docs/live-updates.md`.

## How the parts fit

- **One plain object per stream, created outside React,** owns the
  connection and the latest state, and components subscribe to it. No
  component opens a stream. Only the server writes this state.
- **Streams are opened by use.** The registries (`games.ts`, `lobby.ts`) open
  a stream at the first `take` and close it after the last `release`, once
  the task in hand is done, so React's development double mount keeps one
  stream. The user's stream is opened and closed as people sign in and out.
- **What a person does is held beside the game, never written into it,** so
  nothing is rolled back. A move in a round (`pendingMove.ts`) is laid over
  the game at once, and sent again when waiting may cure its failure. A room
  action, such as taking a seat or deleting (`roomActions.ts`), is neither:
  one that a person confirmed must not repeat by itself after an outage.
- **What the page shows may lag behind the game,** while a completed trick is
  held on the table (`display.ts`). The game's own state is always the
  latest, and a person's own move ends the hold.
- **The page decides that a stream is dead,** not the browser, and never
  gives up (`liveStream.ts`). The limits are in `timings.ts`, and are set
  against the server's ten-second heartbeat and Chromium's own check of an
  idle connection. A wake-up, the tab becoming visible or the browser coming
  online, replaces a stream that has been silent for too long at once. A
  device that wakes with the tab already in front and the network unchanged
  may report neither, and then the limit on silence applies. After a sleep
  the first stream opened may still be sent on the dead connection, if the
  browser's own clock stood still too: the limit on a first message then ends
  it, and the next attempt has the connection checked.
- **A failure of a stream raises no toast.** The reconnecting indicator
  (`connectivity.ts`) reports it, and that of start-up and of a paged list,
  once it has lasted two seconds, so a deploy shows nothing.

## Testing

Every live object takes its clock, jitter, wake-ups and `reconnected` as
`LiveDeps`, so tests replace them, and the server, and nothing else. No test
here waits on real time.

- A test that opens the app at `/` needs a handler for the lobby's stream and
  one for `ListFinishedGames`, or the calls are refused, retried, and the
  reconnecting indicator shows. `emptyLobby` (`web/src/test/drivenStreams.ts`)
  and `noFinishedGames` (`web/src/test/finishedGames.ts`) are those.
- What a fake cannot show, how Chromium treats a connection that died without
  a word, is tested against local staging in
  `web/e2e/networkFaults.spec.ts`. Its limits are sums of the page's
  timings, so a change to `timings.ts` may need one there changed.
  Playwright's clock moves the page's time and not the browser's.
