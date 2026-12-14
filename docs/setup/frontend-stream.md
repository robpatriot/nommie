# Front end: the rest of step 7

Step 7 is the front end, planned as eight steps. The first seven are
done: the layout function, the app's foundations, the live-state object,
the read-only table, moves, pauses with the displayed moment, and the
setup screen, the room's actions, Game Over and the tests in a real
browser, described in `docs/table-layout.md`, `docs/web-app.md`,
`docs/live-state.md`, `docs/game-room.md` and `docs/testing.md`. This file
holds what is left.

Read before working here: the decisions D-05, D-33 to D-37 and D-42,
with "Errors" in `docs/api.md`. Read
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

**Beside the eighth step, the follow-ups of the network-fault tests:** one
stream, run in a worktree of its own, in two steps, each with a design
session, a branch and a pull request.

1. **The whole-game test's setup race.** `web/e2e/wholeGame.spec.ts` has
   the guest take a seat and the host add an AI player straight after,
   without waiting for the seat to show on both pages. The host's
   `AddAI` can then go with a version the guest's `JoinGame` has moved on,
   and the server refuses it as a version conflict, with an error toast.
   It wins that race by timing. `startGame` in
   `web/e2e/networkFaults.spec.ts` shows the waits that close it.
2. **Slow recovery from a silent network.** A move made while the network
   is silent usually lands about 15 s after the network returns, but about
   45 s in about one case in five. Chromium checks an HTTP/2 connection
   only when a request starts on it after about 10 s with nothing
   received, then gives it up when a ping goes unanswered for about 10 s.
   If the server's last heartbeat came just before the silence, the
   page's early retries trigger no check, and the next chance comes only
   with the page's next attempt, after its 25 s silence limit
   (`SILENCE_LIMIT_MS`). Whether, and how, the page should give up sooner
   on an attempt that receives nothing is the design question. The
   silent-bid test in `web/e2e/networkFaults.spec.ts` shows it (41 s of
   its 60 s limit) only in untraced runs: traces slow the run enough to
   hide it.

**The eighth step: the lobby lists, the history, settings, admin and the
guide.** The back end for all of them is built (`docs/api.md`). It is done
in six parts, in the order below, each with its own design session, branch
and pull request. They barely touch one another, so each is a diff that can
be read at one sitting, and a fault in one holds up none of the others.

1. **The lobby and the header.** The lobby replaces the home page. It
   comes first because it makes the app navigable, and every later page
   hangs off the header. It uses streams only, so it adds no library.
   - The three lists come from `WatchLobby` (`docs/live-updates.md`).
   - The user stream's list of waiting games is held in a local variable
     in `createApp`, and nothing shows it. Expose it to components here,
     so the lobby can mark which of "my games" are waiting, and the header
     can show the "Next Game" button and its count.
   - The lobby's create-game form is what the browser tests start a game
     with (`web/e2e`), so they change with it, and their sign-in waits
     for the home page's "Welcome" heading. The stream of the
     network-fault follow-ups changes `web/e2e` too.
   - v2's lobby is `components/LobbyClient.tsx`, `GameList.tsx`,
     `CreateGameModal.tsx`, `Header.tsx` and `ResumeGameButton.tsx` of
     its front end, described in `v2-behaviour-lobby.md` (3.6) and
     `v2-behaviour-ui.md` (8.6). What already departs from it: three live
     lists where v2 had two polled ones (D-28), so no "Refresh list"
     button, and a count on the "Next Game" button (D-29).
   - **To raise in this part's design, one at a time:**
     - **What a card's buttons do.** v2's "Join" and "Rejoin" took the
       seat and opened the game at one press, and the host had "Delete"
       on the card. Each of those calls needs the game's version, and a
       lobby entry holds none. The room already makes all three, through
       the games' registry (`web/src/live/games.ts`), with its dialogs
       and toasts. The choices: the lobby takes the game through the
       registry and runs the room's action on the first snapshot; or a
       card only links to the room.
     - **What a card shows.** v2's showed the players as "n / 4", the
       seats open, the phase and "Updated 5m ago". An entry here holds
       the host and the four seats' names, as D-28 asks, and whether the
       game has started, but no phase and no time.
     - **The header's menus.** v2 had a menu under the brand (Lobby,
       Guide, Admin) and one under a round button of the person's
       initials (their email, Settings, Sign out), with a trail
       ("Lobby / Game 12") between. The guide, admin and settings pages
       come in later parts, so decide what the header holds until then.
       The page is sent no email: the initials and the menu's heading
       can come only from the display name.
     - v2's lists each had a search box, by name or id. v2 had a "Your
       turn" label for a card and never showed it, marking the card with
       an accent border alone.
2. **Settings, on the standard theme alone.** The account kept current
   from the user stream, the settings page, the language, the colour
   scheme, playing a card at one press, and the pauses. The choice of
   theme comes with the themes.
   - **Playing a card at one press** is the card-confirmation setting
     switched off (D-36). Build it with the settings: no play button, a
     press on a playable card plays it, and v2's status line shows under
     the hand's title ("Tap a legal card to play immediately", "Waiting
     for {name}", "Pausing..."). The line was liked; do not drop it.
   - The pause settings replace the source of `DEFAULT_PAUSES`
     (`web/src/live/display.ts`), which `createApp` passes to the games'
     registry, and nothing else.
   - **Settings** are described in `docs/api.md` and
     `docs/live-updates.md` (the `account` message). The pause length is
     whole milliseconds, 0 to 10000: the settings page shows and takes it
     in seconds, with one decimal place at most ("2", "1.5"), and
     converts. Nobody is asked for milliseconds.
   - **To raise in this part's design:** the page is static, so its first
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
3. **The history.** The lobby's five finished games and the page of all of
   them. Add TanStack Query here (D-34), the first part with plain
   request-and-response data.
   - The lobby's five finished games come from `ListFinishedGames`
     (`docs/api.md`), fetched when the lobby opens and not refreshed while
     it shows (D-26). The history page pages through the same call.
4. **Admin.** The search of users, granting and revoking the admin role,
   and the audit log (`docs/api.md`, "Admin").
5. **The themes.** There are three, standard, high roller and oldtime, and
   oldtime is offered openly, unlike v2, which defined it and hid it: it
   has never been judged as a theme on offer. By this part the switching
   is built, so the work is the look alone, each theme agreed by eye.
6. **The guide.** Last, because it describes the lobby, the settings and
   the "Next Game" button, which are settled by then.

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
- **To raise:** in fr-FR, de-DE, es-ES and it-IT, `setup.status.notReady`
  says "{names} is ready" with a verb in the singular, which reads wrongly
  when several names are listed. The message knows only `viewer`, not how
  many names there are.
- **To judge by eye in the setup gallery** (`/dev/setup`): at 320 px the
  three stat cards wrap two and one, more so in German.
- **To judge by eye in the Game Over gallery** (`/dev/gameover`): the
  page is capped at `--page-width` (40rem), as the setup screen is, so the
  statistics and the scores sit side by side from about 640 px, each
  narrow, and the player cards never take two columns. v2's page was wider. A
  wider cap for this page is a question to raise. At 320 px the tiles'
  labels wrap to two lines, more so in German and French.
- **To judge by eye in the gallery:** the marks of a hold (the winning
  card's ring, the winner's seat tint, the "Won" pill tinted for a bid made
  or missed, the points pill), the "Last trick" panel, and the score sheet
  at 320, 480 and 900 px (`?fixture=history-many`).

## Learned the hard way

- `docker service logs` of the backends, asked for everything, prints
  slowly, never exits and leaves out the newest lines once staging has run
  a few games. With `--since` it exits at once (`web/e2e/backends.ts`).
- The winner of a trick may lead the next while it is held, so during a
  hold the hand's cards can be buttons. A browser test that waits for the
  cards to stop being buttons after playing one hangs; wait for the card to
  leave the hand and "Playing…" to go (`web/e2e/play.ts`).
- Playwright's `click()` returns once the click is made, not when the
  page's call ends. Two people's room actions one straight after the other
  both go with the same version, and the server refuses the second as a
  version conflict. In a browser test, wait for each action to show before
  the other person's (`web/e2e/networkFaults.spec.ts`, `startGame`).
- `scripts/test e2e --browser` prints nothing until it ends. Add `-v` for
  each test's time. To see how long each wait took, set `DEBUG=pw:api`:
  every line it prints carries the time since the last. Tracing every
  test (`-- --trace on`) slows the run enough to hide a timing fault.
  The backends' log (`docker service logs --since`) shows when each
  stream opened and ended.
- Swarm places each new connection on the next backend in turn. In the
  browser test the two people's game streams usually land on one backend
  first, and one return to the game's page moves the second to the other.

- jsdom (31) implements no `showModal()` or `close()` on `<dialog>`. The
  test setup stands in for both; the dialog handles Escape and the
  backdrop itself so its tests exercise its own code.
- A control inside a table's `<caption>` becomes part of the table's
  accessible name. The scores' "History" button sits outside the table.
- `react-hooks/refs` refuses a custom hook that returns a ref with the
  handlers that use it, even when the ref is read only in those handlers.
  Keep the ref and its handlers in one component, as `ConfirmedButton`
  does.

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
  bids only on it, and the page holds no rule.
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
