# Front end: the rest of step 7

Step 7 is the front end, planned as eight steps. The first six are done:
the layout function, the app's foundations, the live-state object, the
read-only table, moves, and pauses with the displayed moment, described in
`docs/table-layout.md`, `docs/web-app.md`, `docs/live-state.md` and
`docs/game-room.md`. This file holds what is left.

Read before working here: the decisions D-05, D-33 to D-37, D-39 and D-42,
with D-19 and D-20 for the connection and errors. Read
`docs/rewrite/v2-reference/v2-behaviour-ui.md` when work reaches its area,
and the v2 source at `../nommie-v2/apps/frontend` where the description is
not enough.

Each step has its own branch and pull request. Propose its approach before
building it.

**v2's look is the starting point (D-33).** Plan each part to look and
behave as v2's did, written afresh. Then propose improvements one at a
time, each with its reason, and build those agreed. Do not design a new
look from the decisions alone: the first plan for moves did, and was
turned down.

## The steps left

7. **Setup and Game Over,** then the complete game in a real browser
   (D-41), with the real-browser scenarios of D-39. The two-instance part
   runs on the staging stack, with Caddy, from the ninth pull request of
   step 6; how is to be discussed when it is reached. The browser test can
   sign its players in as `docs/sign-in.md` shows.
   - Game Over replaces the line the room shows for a finished game. The
     round hold of the game's last round already shows over the finished
     snapshot, before that line.
8. **The lobby lists, the history, settings, admin and the guide.** Needs
   the seventh and eighth pull requests of step 6; of the eighth, settings
   is built and admin is not. Add TanStack Query here (D-34). It may be
   split when reached.
   - **Playing a card at one press** is the card-confirmation setting
     switched off (D-36). Build it with the settings: no play button, a
     press on a playable card plays it, and v2's status line shows under
     the hand's title ("Tap a legal card to play immediately", "Waiting
     for {name}", "Pausing..."). The line was liked; do not drop it.
   - The user stream's list of waiting games is held in a local variable
     in `createApp`, and nothing shows it. Expose it to components here,
     so the lobby can mark which of "my games" are waiting.
   - The lobby's five finished games come from `ListFinishedGames`
     (`docs/api.md`), fetched when the lobby opens and not refreshed while
     it shows (D-26). The history page pages through the same call.
   - The pause settings replace the source of `DEFAULT_PAUSES`
     (`web/src/live/display.ts`), which `createApp` passes to the games'
     registry, and nothing else.
   - **What the API now offers for settings** (`docs/api.md`,
     `docs/live-updates.md`): `GetMe` returns the settings beside the user;
     the user stream sends an `account` message (the `User` and the
     `Settings`) first and again on every change, from any tab or device;
     `SetSetting` sets one setting and answers with all of them;
     `SetDisplayName` answers with the `User`. There are three themes,
     standard, high roller and oldtime, and oldtime is offered openly,
     unlike v2. The pause length is whole milliseconds, 0 to 10000: the
     settings page shows and takes it in seconds, with one decimal place
     at most ("2", "1.5"), and converts. Nobody is asked for milliseconds.
   - **To raise in this step's design:** the page is static, so its first
     paint comes before `GetMe` answers. v2 avoided a flash of the wrong
     theme by keeping the theme and colour scheme in `localStorage`, read
     by a small script before the first paint, and the locale in a cookie.
     v2 also kept tabs of one browser in step through the `storage` event,
     applying what it heard without writing it back. Here the `account`
     message does that for every tab and device, and it reaches the tab
     that made the change too: decide how that tab treats its own change
     coming back, so that a control changed twice quickly does not flick
     to the first value. Decide too what a signed-out page shows, which has
     no stream: v2 put the defaults back on signing out.

## Open in any step

- **To judge on a real phone:** where the side column is below the table,
  the bid and trump panel is below the hand, as in v2. The bid field, and
  the first trump tile, take the focus on the viewer's turn, which scrolls
  them into view. Look at both before proposing anything.
- **To raise:** the "Table bids" list gives each seat's position as a word
  (bottom, left, top, right), as v2's did. Under the stacked seats of a
  narrow screen the words match nothing on the table.
- **To raise:** in es-ES at the narrowest screens a seat's "Apuesta 2" and
  "Bazas 0" are cut off at the seat's edges. It predates moves.
- Every size is in `METRICS`, chosen by arithmetic and not changed since.
  To judge: the largest card, `cardWidthMax` (88 px), leaves a large window
  mostly empty.
- To try: a slight rotation of each card of the cross (D-36).
- A short, wide window (700 × 340, like a phone held sideways) still
  scrolls: at the smallest cards the cross table is 319 px high and the
  space for it about 280. Left, since phones are expected to be held
  upright, where the stacked table fits.
- The translations were written in sessions and have not been checked by a
  native speaker.
- **To judge by eye in the gallery:** the marks of a hold (the winning
  card's ring, the winner's seat tint, the "Won" pill tinted for a bid made
  or missed, the points pill), the "Last trick" panel, and the score sheet
  at 320, 480 and 900 px (`?fixture=history-many`).

## Learned the hard way

- jsdom (31) implements no `showModal()` or `close()` on `<dialog>`. The
  test setup stands in for both; the dialog handles Escape and the
  backdrop itself so its tests exercise its own code.
- A control inside a table's `<caption>` becomes part of the table's
  accessible name. The scores' "History" button sits outside the table.

## v2's tests of moves

Step 5 went through section K of `v2-test-scenarios.md` (bidding, trump
selection, trick play, optimistic updates, rollback, action dispatch, phase
controls) and the game room's lines of section G (D-41). Each line has a
test in `web/src/game/moves.test.tsx`, `web/src/live/pendingMove.test.ts`
or `web/src/table/withPending.test.ts`, except these, which no longer
apply:

- A bid out of range clamped on blur and on submit: a typed bid is never
  changed (D-36).
- "Bid must be at least {min}": the least is always 0 and the field takes
  only digits.
- The allowed range shown before the viewer's turn: the server lists the
  bids only on it, and the page holds no rule (D-14).
- The submit button named after the value ("Submit bid of 4"), and reading
  "Submitting" while pending: the form goes as soon as the bid is made.
- The previous round's bids on the seats and "Last round's final position"
  during bidding: the seats show this round's bids (D-33), and the last
  trick is held for the pause, not for the whole of bidding.
- "Hand will appear once available" for an empty hand: an empty hand keeps
  its place and says nothing.
- The "Legal cards:" hint: replaced by "Any card" (D-36).
- Playing with confirmation off, and "Pausing..." in the status line under
  the hand: step 8. "Pausing..." on the strip's button is tested with the
  pauses.
- A toast on a successful bid, trump or card (D-36).
- Every rollback test: nothing is edited locally, so nothing is rolled
  back. The tests of a refused move stand in their place.
- A bid with no game held shows a toast: no control exists without a game.

## v2's tests of pauses and the history

Step 6 went through the lines of `v2-test-scenarios.md` on the held trick
and the score history. "Pausing..." on the disabled play button, the last
trick shown between rounds, and the score sheet's rows have tests in
`web/src/game` and `web/src/live`. These no longer apply:

- The Bidding view's "Last round's final position": the seats show this
  round's bids, and the last trick is held for the pause, not for the whole
  of bidding.
- The "Show score history" button disabled while history loads: nothing is
  fetched, so there is no loading state.
- History fetched once when the room mounts, refreshed on return, and
  refetched when the cache ends before the final round: the history is
  read from the snapshot.
