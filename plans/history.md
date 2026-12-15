# The history: finished games in the lobby and on a page of their own

## Goal

A player sees the games they have finished. The lobby gains a panel,
"Recently finished", with their five most recent, and a link from it leads
to a new page, `/history`, that lists all of them, twenty at a time.

The back end is built and does not change: `LobbyService.ListFinishedGames`
(`proto/nommie/v1/lobby.proto`, `docs/api.md` under "Finished games"). This
is the front end's first plain request-and-response data. It is held
without TanStack Query, in the app's own style.

The old Rust version had neither the list nor the page, so there is no
screen to copy. Both are built from the lobby's existing look: its panels,
its tokens and its ways of naming a player.

## Acceptance criteria

Unless a criterion says otherwise, each is shown by a test that runs the
whole app on the fake server (`renderApp`, `createFakeServer`), signed in,
with a `listFinishedGames` handler written by the test. "The player" is the
signed-in user. Tests run in React's strict mode, which mounts a page
twice, so a request made on opening may be sent twice, the first
abandoned. No criterion fixes how many requests an opening sends: "a
request is sent" means at least one, and every one sent carries the
arguments named. Where a criterion says no further request is sent, count
from after the list first shows.

### A finished game's row

The same row shows a game in the lobby's panel and on the history page.

1. A row is an `article` whose accessible name is the game's name. The
   name is a heading inside it.
2. It shows "Game {id}" with the game's id, as a lobby card does.
3. It shows when the game ended in a `time` element. Its `datetime`
   attribute is the end as an ISO 8601 instant (`Date.toISOString()` of
   `ended_at`). Its text is that instant formatted by
   `Intl.DateTimeFormat(<the page's locale>, { dateStyle: "medium",
   timeStyle: "short" })` in the browser's time zone. A test computes the
   text it expects with the same call. A game sent with no `ended_at` shows
   "–" and no `time` element.
4. It lists the four seats in an ordered list, the highest score first and
   seats level on score in seat order. Each item shows the seat's name and
   its score.
5. A seat's name is the one `seatNames` (`web/src/table/seatNames.ts`)
   gives for the four occupants in seat order, shown by `PlayerName`: an AI
   player carries the AI marker, an AI player that took the seat of someone
   who left reads as `table.aiFor` gives it, and two seats with one name
   are numbered. The seat a human with the player's own user id holds
   carries the "you" marker; no other seat does.
6. A seat sent with `won` true is marked as a winner: a "★" hidden from
   assistive technology, with the word of the message `history.row.winner`
   available to it. When all four seats are sent with `won` true, or none
   is, no seat is marked.
7. It holds a link, "View game", to `/games/<id>`.

### The lobby's panel

8. The lobby has a fourth panel: a `section` whose accessible name is
   "Recently finished". It comes after "Games to join" and "Games to watch"
   in the document.
9. When the lobby opens, a `ListFinishedGames` request is sent with
   `page_size` 5 and an empty `page_token`.
10. Until it is answered the panel shows the loading line (the message
    `loading`). The lobby's other panels and stat cards do not wait for it:
    with the lobby stream's lists sent and the request unanswered, the
    three live panels show their games.
11. Answered with no games, the panel shows "No finished games yet." and no
    link to the history page.
12. Answered with games, the panel shows a row for each, in the order sent,
    and a link "All finished games" to `/history`. The link shows whether
    or not the answer carried a `next_page_token`.
13. The list is not refreshed while the lobby shows. After the panel shows
    its games, none of these sends another `ListFinishedGames` request: the
    fake clock advanced by ten minutes, a new message on the lobby stream,
    typing in the search box.
14. Leaving the lobby and returning to it sends the request again. While
    it is unanswered the panel shows the loading line, not the earlier
    games.
15. The stat cards' figures are the same with and without finished games.

### The lobby's search

16. The search box shows when the finished games are the only games: the
    three live lists empty and the panel holding at least one game.
17. A query filters the panel as it filters the live lists. A finished
    game matches when the query, trimmed and without regard to case, is
    part of its name, its id in decimal, or the name of a person at its
    table, the person an AI player plays for included. An AI player's
    placeholder name matches nothing.
18. With games and no match, the panel shows "No games match your search"
    and keeps the "All finished games" link.

### The history page

19. `/history` shows a page with the heading (level 1) "Game history" and,
    under it, the line "Every finished game you played in, newest first.".
    The header's trail reads "Lobby / History", "Lobby" being a link to `/`,
    as on the settings page.
20. When it opens, a `ListFinishedGames` request is sent with `page_size`
    20 and an empty `page_token`. Until it is answered the page shows the
    loading line.
21. Answered with no games, it shows "You haven’t finished a game yet."
    and no "Show more" button.
22. Answered with games, it shows a row for each in the order sent. A
    button "Show more" shows exactly when the latest answer carried a
    non-empty `next_page_token`.
23. Pressing "Show more" sends one request with `page_size` 20 and the
    `next_page_token` of the latest answer as `page_token`. Until it is
    answered the button is disabled and reads "Loading…", the rows already
    listed stay, and a second press sends nothing.
24. Its answer's games are added after those listed, in the order sent.
    The button then follows criterion 22: it stays for a further page and
    goes when the answer has no token.
25. When the button goes after an answer that added games, the focus moves
    to the "View game" link of the first game added. When it goes after
    an answer with no games, the focus moves to the "View game" link of
    the last game listed. When the button stays, the focus stays on it.
26. The page has no search box.

### Failures

These hold for all three requests: the lobby's, the history page's first,
and a "Show more".

27. A request that fails with any error other than `UNAUTHENTICATED` is
    sent again by the back-off (`docs/live-state.md`, "The back-off"),
    with the same `page_size` and `page_token`, until it is answered. This
    holds for a failure waiting cannot cure too: shown with a handler that
    throws `serverError` with `INVALID_CURSOR` until the test lets it
    answer, after which the games show. The test asserts that further
    requests were sent as the clock advanced, not how many.
28. While it is retried the place keeps its loading state: the loading
    line, or the disabled "Loading…" button with the rows kept. No toast
    is raised and no error or "Try again" button shows.
29. The reconnecting indicator shows once a request has been failing for
    `INDICATOR_DELAY_MS`, and clears when it is answered, as for a stream.
30. `RATE_LIMITED` waits at least its `retry_after` before the next
    attempt.
31. A wake-up (the fake wake) ends the wait and the request is sent at
    once.
32. Leaving the page while a request is being retried stops it: no
    further `ListFinishedGames` request is sent however far the clock is
    advanced, and the reconnecting indicator clears.
33. A request that fails with `UNAUTHENTICATED` is not sent again. The
    player sees sign-in, as after any call.

### Messages

34. Every new message is in all five message files with en-GB's keys and
    placeholders: the existing `web/src/i18n/messages.test.ts` shows it.

### In a real browser

35. `web/e2e/wholeGame.spec.ts`, after the game is over and its existing
    checks have passed: the host returns to the lobby, where the panel
    "Recently finished" holds a row named by the game's name that shows
    both people's names. The host follows "All finished games" and the
    page at `/history` holds the same row. The host follows its "View
    game" link and is at the game's address, on the Game Over page.

### The gallery

36. `/dev/history`, in development only, shows the panel's rows and the
    history page's list at 320, 480, 900 and 1280 px, with
    `?fixture=<id>&width=<px>` and `&locale=<locale>` as the other
    galleries have. Its fixtures: one winner who is the player; two
    winners; all four level; a long game name with long player names; a
    game the player left, an AI player in their seat. Shown by
    `scripts/lint` passing (its `scripts/check-prod-build` refuses a
    gallery in a production build); it is judged by eye, with no test.

## Decisions

1. **Compact rows, one look for both places.** A finished game is a short
   row: name, end, four players with their totals, the winner marked, and
   a link. The lobby's panel and the history page use the same row.
   - Why: five full lobby cards would take about as much room as the three
     live lists together, for old news; and the history page lists many.
     One row means one thing to build, test and keep.
   - Rejected: the lobby's card for finished games (too large for the
     lobby); rows in the lobby with cards on the page (two looks for one
     kind of data).

2. **The panel sits last in the lobby, full width,** below "Games to
   join" and "Games to watch". Finished games are the least urgent thing
   on the page.

3. **The seats are listed by score, highest first,** not in seat order. A
   row is read as a result. The names still come from `seatNames` over the
   seats in seat order, since an AI player's placeholder name follows its
   seat number.

4. **Nobody is marked the winner when all four seats won,** or none did.
   The Game Over page follows the same rule: every seat marked says no
   more than none.

5. **The end shows as a date and a time of day,** in the page's locale
   and the browser's time zone, not as an age ("3d ago") as a live card's
   "Created" does. Several games can end in one day, and the history
   reaches back months, where an age says little.

6. **"Show more" on the history page, twenty games at a time.** The
   button adds the next twenty below those listed and goes when none are
   left.
   - Why: the server offers only "the page after this one", with no total
     and no way back. Nothing loads unasked.
   - Rejected: Previous and Next pages (the page would have to keep each
     page's token to go back, and could never say "page 3 of 7"); loading
     as the page scrolls (loads unasked, makes the foot of the page hard
     to reach, and needs a keyboard route of its own).

7. **The lobby's search filters the panel too,** by the rule of the live
   lists, and the box shows when finished games are the only games.
   - Why: it is one box for the whole lobby; a panel that ignored it would
     look broken.
   - It searches only the five shown. The history page has no search: the
     server offers none, and filtering only the pages loaded would mislead.

8. **Every failure is retried by the back-off, with the reconnecting
   indicator, and no error is ever shown in place.** Only
   `UNAUTHENTICATED` ends it, which the session handles.
   - Why: the lobby's lists beside the panel do exactly this
     (`startLiveStream` never gives up), so the panel heals itself as they
     do after a dropped connection. The indicator's "Details" shows the
     latest failure and its trace id. A fault that never clears costs one
     small request every ten seconds, which is already accepted for the
     streams.
   - Rejected: an error in place with a "Try again" button and no
     automatic retry (after a dropped connection the live lists would come
     back and the panel would wait for a press); the start-up check's
     rule, which retries only failures waiting may cure and shows an error
     for the rest (a second rule inside one page, for a case that needs a
     bug to occur).
   - The app's rule that a page which cannot load, for a reason waiting
     will not cure, shows its error with a retry button stays for
     start-up (`web/src/app/StartFailed.tsx`). These lists are the
     exception to it, and the documents that state the rule say so
     (Tasks).

9. **The link "All finished games" shows whenever the panel holds a
   game, and is the only way to the page.** No menu holds it.
   - Why: the link is then always in one place. With five games or fewer
     the page shows the same games, which costs nothing.
   - Rejected: showing it only when more than five exist (it would come
     and go, and a player with four games would have no sign a history
     exists); an entry in the account menu as well (one more item to keep,
     not asked for).

10. **Nothing is cached between the lobby and the history page, or
    between visits.** Each opening fetches afresh and shows the loading
    line meanwhile.
    - Why: the lists are read on one page each and never refreshed in the
      background. None of the signs for bringing in TanStack Query appears
      (a cache shared between pages, invalidation from more than one
      place, merged duplicate requests, background refreshing). If the
      implementation finds one, it raises it before building round it.

11. **After a "Show more" that removes the button, the focus moves to the
    first game added,** or to the last game listed if none was added.
    Otherwise the focus would be lost with the button,
    and a keyboard or screen-reader user would be returned to the top of
    the page. While the button stays, the focus stays on it, so that it
    can be pressed again.

12. **A check at the end of the whole-game browser test,** not a new
    browser test. That test already finishes a game; a few lines there are
    the only proof that the page and the real server agree, and need no
    new person, game or worker.

13. **A gallery, `/dev/history`.** A finished game takes 26 rounds to
    make by hand, so without fixtures the rows could not be judged by eye
    at each width and in each language.

None of these needs a record in `docs/adr/`: each is cheap to reverse and
touches one area.

## Affected

### Binding

- **No change to the API, the server or `proto/`.** No generated code
  changes.
- **No new dependency.** TanStack Query is not added.
- **The route `/history`,** added in `web/src/app/router.tsx` as a child
  of the root route.
- **The header's trail** (`web/src/app/Header.tsx`) reads "Lobby /
  History" at `/history`. Nothing else in the header changes: neither
  menu gains an item.
- **`Services`** (`web/src/app/services.ts`) gains what the pages need to
  fetch finished games with retries, made once in `createApp` from the API
  and the app's `LiveDeps`. Its retrying uses `Backoff`, `pause` and a
  `connectivity.source()`, as `createSession` and `startLiveStream` do. It
  does not use `isTransient`: every failure but `UNAUTHENTICATED` is
  retried.
- **`createSession`, `startLiveStream` and the pending move keep their
  behaviour.** Their code changes only if the retry loop is shared with
  them, and then their tests pass unchanged.
- **`matches`** (`web/src/lobby/lobbyModel.ts`) keeps its rule for a
  `LobbyGame`. The same rule applies to a `FinishedGame`.
- **Messages,** en-GB wording, each added to all five files:

  | Key | en-GB |
  |---|---|
  | `lobby.lists.finished.title` | Recently finished |
  | `lobby.lists.finished.empty` | No finished games yet. |
  | `lobby.lists.finished.all` | All finished games |
  | `header.history` | History |
  | `history.title` | Game history |
  | `history.description` | Every finished game you played in, newest first. |
  | `history.empty` | You haven’t finished a game yet. |
  | `history.showMore` | Show more |
  | `history.loadingMore` | Loading… |
  | `history.row.view` | View game |
  | `history.row.winner` | Winner |

  "Game {id}" is the existing `lobby.card.game`; the loading line the
  existing `loading`; "No games match your search" the existing
  `lobby.search.noMatches`. Apostrophes are written `’`.
- **Styles** use only the tokens of `web/src/styles/tokens.css`, and
  nothing changes at a set width of the window: a row's parts wrap by the
  space they have. The panel takes the look of the lobby's panels
  (`web/src/lobby/GameList.module.css`); buttons and the "View game" link
  take theirs from `web/src/styles/controls.module.css`.
- **The fake server keeps its rule:** a method with no handler answers
  "unimplemented". Every existing test that opens the lobby therefore
  needs a `listFinishedGames` handler, or its request is retried for ever
  and the reconnecting indicator shows. A handler that answers no games is
  added to `web/src/test/` beside `emptyLobby`, and each such test is
  given it. These tests are in `web/src/lobby/`, `web/src/app/` and
  `web/src/game/`; find them by their `watchLobby` handlers
  (`web/src/live/liveLobby.test.ts` makes the lobby's object directly,
  opens no page and needs none). No assertion of an existing test
  changes, with one exception: `notLobby` in
  `web/src/game/tableActions.test.tsx`, which removes the call the lobby
  makes by itself on opening, removes `ListFinishedGames` as it removes
  `WatchLobby`.
- **The history page's column is at most `--page-width-medium` wide,**
  as the settings page's is. No test shows it: jsdom lays nothing out and
  tests import no styles. The gallery shows it.
- **The row and the list take what they show as props and use no
  services,** as `Setup` and `GameOver` do, so the gallery can show them.

### Suggested shape

Written from reading the code; none of it has been compiled or run.

- **A new folder, `web/src/history/`:**
  - `finishedGames.ts`: `createFinishedGames(api, deps: LiveDeps)`
    returning one method,
    `page(pageSize, pageToken, stop: AbortSignal):
    Promise<ListFinishedGamesResponse | null>`. It loops: call
    `api.lobby.listFinishedGames({ pageSize, pageToken }, { signal: stop
    })`; on an answer, close the connectivity source and return it; on
    `UNAUTHENTICATED` or once `stop` is aborted, close the source and
    return null; on any other failure, `source.down(error)`, then
    `pause(deps.clock, deps.wake, wait.ms, stop, wait.floor)` with `wait`
    from `backoff.after(error)`. The source is made at the first failure,
    so a request that succeeds at once never touches the indicator. A
    failure that is not an `ApiError` is turned into one with
    `toApiError(reason, newTraceId())`, as `createSession` does.
  - `useFinishedGames.ts`: `useFinishedGames(pageSize)` returning
    `{ games: readonly FinishedGame[] | null, more: boolean, loadingMore:
    boolean, showMore: () => void }`. An effect makes an `AbortController`,
    asks for the first page, and aborts on clean-up, which both stops the
    retrying and makes a late answer ignored. `showMore` asks for the next
    page with the token held and the same controller's signal. The lobby
    calls it with 5 and ignores `more`; the page calls it with 20.
  - `historyModel.ts`: pure functions. `ranked(seats, names)`: the seats
    by score, ties in seat order, each with its name and whether it is
    marked the winner. The winner rule is decision 4.
  - `FinishedRow.tsx` and its CSS Module: props `game`, `userId`, the
    locale, and the heading's level (3 in the lobby's panel under its
    level 2 heading, 2 on the page). `Intl.DateTimeFormat` is called
    directly with the locale from use-intl's `useLocale()`; use-intl's own
    date formatter may want a time zone configured on the provider.
  - `FinishedList.tsx`: the rows in a list, from `games` and `userId`.
  - `HistoryPage.tsx` and its CSS Module: the page, with `useUser()`,
    `useFinishedGames(20)`, the button, and a ref to the list for the
    focus of decision 11.
- **`web/src/lobby/LobbyPage.tsx`** calls `useFinishedGames(5)`, counts
  the finished games in `any`, and renders the panel after the `.lower`
  block: a small component in `web/src/lobby/` (`FinishedPanel.tsx`) that
  holds the section, its heading, the loading, empty and no-match lines,
  `FinishedList` and the link. It reuses the classes of
  `GameList.module.css` for the panel, its title and its lines.
- **`matches`** takes `{ name, gameId, seats: readonly Occupant[] }`, and
  the panel passes a finished game's occupants
  (`game.seats.map((seat) => seat.occupant)`, less any undefined).
- **`web/src/dev/HistoryGallery.tsx`,** loaded in `web/src/main.tsx` at
  `/dev/history` as the other galleries are, with fixtures built by a new
  `finishedGameEntry` helper in `web/src/test/` that the tests use too.
- **`web/e2e/wholeGame.spec.ts`:** the Game Over page's "Leave" button
  goes to the lobby and calls nothing. The game's name is the one the test
  gave it when creating it (`web/e2e/room.ts`).
- **Tests,** written by the test engineer from the criteria:
  `web/src/history/historyPage.test.tsx`, `finishedRow.test.tsx`,
  `historyModel.test.ts`, `web/src/lobby/lobbyFinished.test.tsx`, and
  cases for a finished game in `web/src/lobby/lobbyModel.test.ts`.

## Open questions

None.

## Tasks

- [ ] Confirm whether pull request #152 (`fix-whole-game-test`), which
      edits `web/e2e/wholeGame.spec.ts`, has merged. If it is still open,
      say so before editing that file: the two will meet in a merge.
- [ ] The fetch with retries, and its place in `Services` and `createApp`.
- [ ] The hook, the model's pure functions, the row and the list.
- [ ] The lobby's panel, its search and the search box's condition.
- [ ] The history page, its route and the header's trail.
- [ ] The messages, in all five files.
- [ ] The test helpers in `web/src/test/`: a handler that answers no
      finished games, and a builder of a finished game's entry. Give the
      handler to every existing test that opens the lobby.
- [ ] The gallery at `/dev/history`.
- [ ] Tests from the acceptance criteria, by the test engineer
      (`docs/testing.md`, "Who writes the tests"); then plant faults.
- [ ] The check at the end of `web/e2e/wholeGame.spec.ts`.
- [ ] Documents:
  - `docs/history.md`, new: the row, the page, how finished games are
    fetched and retried, the gallery.
  - `docs/lobby.md`: the fourth panel, the search over it, when the search
    box shows.
  - `docs/web-app.md`: `/history` under "Pages" with its width, the trail,
    what `Services` gained, the new test helpers under "Testing".
  - `docs/live-state.md`: the finished games' requests among what reports
    to the reconnecting indicator and uses the back-off.
  - `docs/architecture.md`: `web/src/history` in the front end's map, if
    the map lists the folders.
  - `docs/rewrite/decisions.md`: under D-26 and D-28 remove what is now
    built, keeping what is deferred. In D-34, where it says a hook holds
    the error and a page that cannot load shows an error with a retry
    button, and in D-36, where it gives that rule for a page that fails to
    load, add that the lists of finished games are retried after every
    failure and show no error. The rule itself stays, for start-up.
  - `docs/web-app.md`, "Toasts": the same exception beside "A page that
    cannot load at all shows its error in the page".
  - `docs/setup/frontend-stream.md`: remove the history from "The steps
    left", and add what was learned the hard way.
  - `docs/setup/handover-to-claude-code.md`: the front end's status line
    and the order of work.
- [ ] Run `scripts/test frontend`, `scripts/lint`, `scripts/test e2e
      --browser`, a second `scripts/generate` that changes nothing, and
      `scripts/vuln`.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch `history`, and fix what it finds.

## Notes
