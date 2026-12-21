# Front end: the rest of step 7

Step 7 is the front end. What is built is described in
`docs/table-layout.md`, `docs/web-app.md`, `docs/live-state.md`,
`docs/game-room.md`, `docs/lobby.md`, `docs/history.md`, `docs/admin.md`,
`docs/settings.md`, `docs/guide.md` and `docs/testing.md`. Every step is
done; this file holds the points left open.

Read before working here: "Errors" in `docs/api.md`. Read
`docs/rewrite/v2-reference/v2-behaviour-ui.md` when work reaches its area,
and the v2 source at `../nommie-v2/apps/frontend` where the description is
not enough.

Each step has its own branch and pull request. Propose its approach before
building it.

**v2's look is the starting point.** A long time went into it, and its
faults were technical. Plan each part to look and behave as v2's did,
written afresh. Then propose improvements one at a time, each with its
reason, and build those agreed. Departures already built stand. Do not
design a new look from scratch.

## Open in any step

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
- Every size is in `METRICS` and `SPACING`, chosen by arithmetic and never
  judged by eye.
- **Next:** two units on large screens, in this order. Seen in the gallery
  at 1920 × 1000 and 2560 × 1360
  (`/dev/table?fixture=playing-any-card&width=…&height=…`):
  - **Width.** The felt and the hand's panel take the space's whole width,
    while the cards stop at `cardWidthMax` and the seats and trick stay a
    compact group in the middle. At 1920 the hand's panel is about 1520 px
    wide around four cards, with "Any card" about 700 px from the strip's
    button. They become only as wide as the table needs, centred.
  - **The largest card.** At 88 px the table uses only the top of a tall
    window: more than half the height is empty at 2560 × 1360. Raise
    `cardWidthMax`, judged by eye in the gallery once the width is done, so
    that the whole table grows in proportion.
- **To raise:** the strip's pixel sizes (`SPACING` in
  `web/src/table/layout.ts`) assume the default root font size of 16 px.
  Its button and note stretch to the strip, so their text fits up to a
  root size of about 20 px. Following a larger font exactly would mean
  passing the root font size to the layout.
- To try: a slight rotation of each card of the cross.
- A short, wide window (700 × 340, like a phone held sideways) still
  scrolls: at the smallest cards the cross table is 377 px high and the
  space for it about 280. Left, since phones are expected to be held
  upright, where the stacked table fits.
- The translations were written in sessions and have not been checked by a
  native speaker.
- **To raise:** in fr-FR, de-DE, es-ES and it-IT, `setup.status.notReady`
  says "{names} is ready" with a verb in the singular, which reads wrongly
  when several names are listed. The message knows only `viewer`, not how
  many names there are.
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
- **To check in a real browser:** the ➕ of the lobby's "Create game"
  showed as a box in a headless browser, likely for want of an emoji font
  there.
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
- **To judge by eye:** Oldtime's titles are wider, in capitals; a long
  game's name on a lobby card or the setup screen wraps sooner than in the
  other themes.
- **To judge by eye in the gallery:** the marks of a hold (the winning
  card's ring, the winner's seat tint, the "Won" pill tinted for a bid made
  or missed, the points pill), the "Last trick" panel, and the score sheet
  at 320, 480 and 900 px (`?fixture=history-many`).
- **To judge by eye:** the lobby card's "Delete" is now the filled red
  button of `controls.danger`, beside "Join" or "Rejoin" on every card the
  viewer may delete; no gallery shows it. If it is too loud, v2's lobby
  had a red-outline pill that filled red on hover.
- **To judge by eye:** buttons now take v2's smaller text
  (`--font-size-small`). The lobby's "Create game" keeps the body size.
  The table's buttons (the strip's, "Take your seat back", the bid and
  trump panel's) have not yet been looked at with the new look.
- **To judge by eye:** the standard light theme's danger red was deepened
  to `#cc3b3b` so that text on the red button passes 4.5 to 1. It is also
  the red of every danger text and border in that theme.
- **To judge by eye:** a filled button's hover strengthens its glow and
  leaves the fill as it is, so its text keeps the contrast the test
  checks. v2 changed the fill to 90%, which in the light scheme lowered
  the contrast of white text on red below 4.5 to 1.
- **To judge by eye:** the room's tiles space their heading's letters at
  0.2em, not v2's 0.35em, and have less padding than v2's, so that at
  320 px every language breaks only between words. Each language was
  looked at once at 320 px in the setup gallery's Quick actions.
- **To judge by eye:** the hand sits in a panel framed as the trick
  area is, `handPadding` (0.15 card widths) inside it at its sides and
  bottom; v2's was a little roomier. The strip is 29 px high, 12 px below
  the panel's top, at every card size; the button and the note stretch to
  its height. It has 8 px of padding at its ends. Below it is
  `handChosenRise` (0.18 card widths), the room a chosen card of the top
  row lifts into, so that it stops just under the button. A hovered card
  comes to the front and grows 5% downwards, from its top edge; a chosen
  one keeps that size and lifts 6% of its height, with its ring. The strip's
  button stays in the middle, so "Any card" shows only where it fits in
  half the room beside the button, as the title does.
