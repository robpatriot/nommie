# The history

The games a person has finished: their five most recent in the lobby's
last panel (`docs/lobby.md`), and all of them on the history page at
`/history`. The code is in `web/src/history`; the server's side is
`LobbyService.ListFinishedGames` (`docs/api.md`, "Finished games").

## A row

The lobby's panel and the history page show a finished game the same way
(`FinishedRow`, listed by `FinishedList`):

- An `article` named by the game's name, its heading, level 3 in the
  panel and level 2 on the page, with "Game 12" above it.
- **When it ended,** as a date and a time of day in the page's language
  and the browser's time zone (`Intl.DateTimeFormat`, medium date, short
  time), in a `time` element. A game sent with no end shows "–".
- **The four seats,** an ordered list, highest score first, seats level on
  score in seat order (`ranked`, `historyModel.ts`). Each shows its name
  and its total. The names are `seatNames` over the seats in seat order,
  shown by `PlayerName`, so an AI player's placeholder name follows its
  seat and the person's own seat has the "you" marker.
- **The winners** are marked with a star, hidden from assistive
  technology, and the word "Winner" read in its place. When every seat
  won, or none did, nobody is marked, as on the Game Over page.
- The link "View game", to the game's page.

The row and the list take what they show as props and use no services.

## The history page

`/history`, reached only by the panel's link "All finished games". Its
trail reads "Lobby / History". The heading "Game history" and a line under
it, then the rows, newest first, twenty at a time. "Show more" shows while
the latest answer carried a token for a further page; pressing it asks
for the next twenty, which are added below. While that request is out the
button is disabled and reads "Loading…". The page has no search: the
server offers none, and filtering only the pages loaded would mislead.

When the button goes after an answer, the focus moves to the "View game"
link of the first game added, or of the last game listed when none was
added, so it is not lost with the button. While the button stays, the
focus is put back on it. Focus the person has moved elsewhere meanwhile is
left where it is.

The column is at most `--page-width-medium` wide.

## Fetching

`createFinishedGames` (`finishedGames.ts`), held in `Services` as
`finishedGames`, asks for one page with `page(pageSize, pageToken,
stop)`. `useFinishedGames(pageSize)` holds the games listed, whether a
further page exists, and `showMore`.

- **Fetched on opening, never refreshed.** Each opening of the lobby or
  the page asks afresh and shows the loading line meanwhile. Nothing is
  kept between pages or visits.
- **Every failure but `UNAUTHENTICATED` is retried** by the back-off, with
  the same arguments, until it is answered, and no error shows in place:
  the place keeps its loading state, and the reconnecting indicator
  reports the failure (`docs/live-state.md`). This is the exception to the
  rule that a page which cannot load shows its error with a retry button
  (`docs/web-app.md`, "Toasts"): the live lists beside the panel heal
  themselves after a dropped connection, and so does the panel.
- `UNAUTHENTICATED` ends it; the session shows sign-in, as after any call.
- **Leaving stops it.** Unmounting aborts the request and its retries, and
  an answer that arrives later is ignored.

## The gallery

`/dev/history`, in development builds only, shows the lobby's panel and
the history page's list for each fixture at 320, 480, 900 and 1280 px.
`?fixture=<id>&width=<px>` shows one alone; `&locale=` chooses the
language, and `&theme=` and `&scheme=` the look, as in the table's gallery
(`docs/game-room.md`). Its fixtures are built with `finishedGameEntry`
(`web/src/test/finishedGames.ts`), which the tests use too.
