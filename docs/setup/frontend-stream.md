# Front end: the rest of step 7

Step 7 is the front end. What is built is described in
`docs/table-layout.md`, `docs/web-app.md`, `docs/live-state.md`,
`docs/game-room.md`, `docs/lobby.md`, `docs/history.md`, `docs/admin.md`,
`docs/settings.md` and `docs/testing.md`. This file holds what is left.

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
look from the decisions alone.

## The steps left

**The eighth step**, in parts, in the order below, each with its own
design session, branch and pull request. The back end for all of them is
built (`docs/api.md`).

1. **The themes.** There are three, standard, high roller and oldtime, and
   oldtime is offered openly, unlike v2, which defined it and hid it: it
   has never been judged as a theme on offer. The settings page has no
   theme control yet, the stored theme is not read, and neither the
   browser's copy nor the head's script in `web/index.html` holds the
   theme (`docs/settings.md`): the theme's control and its place in the
   copy and the script come with this part, as well as the look, each
   theme agreed by eye.
2. **The guide.** Last, because it describes the lobby, the settings and
   the "Next Game" button, which are settled by then. "Guide" goes in the
   brand's menu.

## Open in any step

- **To raise:** the display name has no field. The settings page would be
  its home; `SetDisplayName` is built (`docs/api.md`).
- **To judge by eye in the table gallery** (`/dev/table?confirm=off`): the
  one-press status line in the strip, in the button's place, at the
  smallest cards and in German, where it is cut short with an ellipsis.
- **To judge on a real phone:** where the side column is below the table,
  the bid and trump panel is below the hand, as in v2. The bid field, and
  the first trump tile, take the focus on the viewer's turn, which scrolls
  them into view. Look at both before proposing anything.
- **To raise:** the "Table bids" list gives each seat's position as a word
  (bottom, left, top, right), as v2's did. Under the stacked seats of a
  narrow screen the words match nothing on the table.
- **To raise:** in es-ES at the narrowest screens a seat's "Apuesta 2" and
  "Bazas 0" are cut off at the seat's edges.
- Every size is in `METRICS`, chosen by arithmetic and never judged by eye.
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
- **To judge by eye in the Game Over gallery** (`/dev/gameover`): at
  320 px the tiles' labels wrap to two lines, more so in German and
  French.
- **To judge on a real phone:** the header is sticky, so over the table
  it keeps its height on screen while the page scrolls.
- **To raise:** where the header's trail has given way (a game room on a
  narrow screen), it is hidden only from the eye: its box wraps it out of
  sight, so Tab still reaches its "Lobby" link and a screen reader still
  finds the "Breadcrumb" navigation. CSS cannot tell when it has wrapped;
  a fix measures whether it fits. The brand's menu holds the same link.
- **To judge by eye:** with a card's four tiles across, a long host's name
  in the Host tile is cut short and its "you" marker squeezed.
- **To check in a real browser:** the ➕ of the lobby's "Create game" and
  the 🃏 of the brand showed as a box and an odd glyph in a headless
  browser, likely for want of an emoji font there.
- **To judge by eye in the history gallery** (`/dev/history`): the
  finished games' rows at each width and in each language, the long
  names' fixture above all. Not yet looked at.
- **To judge in a real browser:** "Show more" on the history page is
  disabled while its request is out, and the page puts the focus back on
  it when it stays. Whether a browser moved the focus away while it was
  disabled has not been seen.
- **To judge by eye in the admin gallery** (`/dev/admin`): looked at in
  headless Chromium at each width, in German and French and in the dark
  scheme. Not yet judged: the joke's heading at display size on a phone
  (five lines in French at 320 px), and the 🔑 of the ace, which headless
  Chromium drew as a box for want of an emoji font.
- **To check by hand on local staging** (`scripts/staging up`), the admin
  pages' one pass, not yet made: sign in as its admin,
  `admin@example.test`, and in a second browser profile as someone else.
  The account button's amber ring shows for the admin and not for the
  other. Granting gives the other the ring and the brand menu's "Admin"
  with no reload; revoking takes both away and puts the "Admins were led"
  page in place of an admin page left open. The audit log lists both
  changes. Look in both colour schemes, and at a focused account button,
  whose focus outline in the dark scheme is close to the ring's amber.
  Nothing else checks the ring: the tests load no CSS.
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
  the other person's, as `setTable` does (`web/e2e/room.ts`).
- A failed browser test's trace snapshots the page's markup only at each
  action, so a toast raised during a wait is missing from it and from
  `error-context.md`. The trace's screencast frames show it, and its
  network log holds each refused call's body, with the versions sent and
  current.
- `scripts/test e2e --browser` prints nothing until it ends. Add `-v` for
  each test's time. To see how long each wait took, set `DEBUG=pw:api`:
  every line it prints carries the time since the last. Tracing every
  test (`-- --trace on`) slows the run enough to hide a timing fault.
  The backends' log (`docker service logs --since`) shows when each
  stream opened and ended.
- Chromium checks an HTTP/2 connection only when a request starts on it
  more than 10 s after the last byte was received. It then sends a ping,
  and 10 s later, if still nothing has been received, drops the connection
  and fails every request on it with a network error. Aborting a request
  neither triggers nor cancels this, and a page cannot make the browser
  open a new connection any other way. So recovery from a dead connection
  needs one request started more than 10 s after the last byte, then 10 s,
  then one more attempt. This is why `FIRST_MESSAGE_LIMIT_MS` is above
  10 s.
- Playwright's clock jumps the page's time, not the browser's. A page
  limit passed in a jump does not bring Chromium's check of a connection
  any nearer, and retries passed in a jump can all start within its 10 s
  and trigger no check: a timing fault in the browser can show only in
  some runs.
- Swarm places each new connection on the next backend in turn. In the
  browser test the two people's game streams usually land on one backend
  first. Alone, one return to the game's page moves the second to the
  other; with the fault tests opening connections at the same time, where
  it lands is close to chance.
- jsdom (31) implements no `showModal()` or `close()` on `<dialog>`. The
  test setup stands in for both; the dialog handles Escape and the
  backdrop itself so its tests exercise its own code.
- A control inside a table's `<caption>` becomes part of the table's
  accessible name. The scores' "History" button sits outside the table.
- A component holding TanStack Router's `Link` throws when no router is
  above it. A gallery that shows one wraps it in `RouterContextProvider`
  with the app's router on a memory history (`web/src/dev/HistoryGallery.tsx`).
- A request the lobby makes as it opens shows up in every test that counts
  the calls made on going home. Those tests filter out what the lobby asks
  for by itself, by procedure name; a new such request is added to each
  filter (search the tests for `/WatchLobby`).
- use-intl types a plain argument of `t.rich` as text, not an element. To
  set an element into a sentence, wrap its text in a tag of the message
  ("Joined <time>{date}</time>") and give the tag as a function
  (`web/src/admin/UserRow.tsx`).
- A CSS module class that `composes` another file's class cannot override
  that class's properties: the order of the two files is not fixed. Raise
  the specificity instead (`.marker.admin` in
  `web/src/admin/rows.module.css`).
- `react-hooks/refs` refuses a custom hook that returns a ref with the
  handlers that use it, even when the ref is read only in those handlers.
  Keep the ref and its handlers in one component, as `ConfirmedButton`
  does.
