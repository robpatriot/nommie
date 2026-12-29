# Small fixes from the review of the front end

## Goal

Make six of the seven fixes in the "Small ones" item of `docs/open-work.md`,
under "What a review of the front end found": three fields make iOS zoom the
page; the dialog that confirms a delete looks like any other; the "Score
sheet" control is hard to press; the guide is 1px too wide at 320px; the game
room is 1px too tall; and two texts name a test file that does not exist.

The seventh, loading only the chosen language's messages, is a separate piece
of work and stays in `docs/open-work.md`. So does the table on a phone. Neither
is part of this unit.

Each layout fault was measured in Chromium at the commit this plan was written
on, and the causes below are confirmed. The layout fixes were tried as injected
styles and gave the sizes stated.

## Acceptance criteria

1. No text field or menu a person types in or chooses from has a computed
   font size under 16px. Checkboxes and the development galleries are outside
   this.
2. The confirm button of "Delete game" is filled with the danger colour, both
   when opened from the room and when opened from a game's card in the lobby.
3. The confirm button of "Leave" is filled with the danger colour when leaving
   deletes the game, before the start and after it, and keeps the accent colour
   when it does not. If that changes while the dialog is open, the colour
   changes with the dialog's words.
4. The confirm buttons for signing out everywhere and for granting or revoking
   an admin keep the accent colour.
5. The "Score sheet" control is at least 24px high, its words on the line of
   the "Scores" caption, and it does not touch the rule above the first row.
   The scoreboard's rows do not move.
6. At a width of 320px the guide does not scroll sideways, in any language.
   Where there is room its picture of a trick is as it was: 264px by 84px,
   each card 60px by 84px.
7. While a round is bid or played, the document is exactly as tall as the
   window. In setup and at Game Over, where the page is taller than the
   window, its `scrollHeight` is the height of the app's outermost element
   (the only child of `#root`), rounded up. The announcer's words are still in
   the accessibility tree.
8. `docs/testing.md` and `scripts/test --help` name a test file that exists.

## Decisions

- **Fields are 16px everywhere, not only on iOS.** Browser detection and a
  viewport that forbids zooming were rejected; the second takes zooming away
  from people who need it.
- **The danger colour is asked for by the dialog's owner,** by a property that
  is off unless given, since most confirmations delete nothing.
- **Leaving takes the danger colour when it deletes the game.** The outcome is
  the same as "Delete game", and `web/src/styles/controls.module.css` keeps
  that colour for what cannot be undone. Rejected: the accent for every leave.
  The tile that opens the dialog keeps its look.
- **The control grows to fill the caption's line and no more.** 24px is the
  least WCAG 2.2 asks at level AA. 44px would push the scores down, or lie
  over the first row.
- **The guide's cards shrink with their picture.** Everything on a card's face
  is already a share of its width. Rejected: letting the picture scroll, or
  overlapping the cards.
- No decision here needs an ADR: each is cheap to change.

## Affected

### Binding

- `web/src/dialog/ConfirmDialog.tsx`: a new optional property,
  `danger?: boolean`.
- No change to the API, the database, the stored settings, how messages are
  loaded, or the wording of any message.

### Suggested shape

**Fields.** Two rules set `--font-size-small` after `font: inherit`: `.input`
in `web/src/settings/SettingsPage.module.css` (the name and the pause) and
`.select` in `web/src/game/Setup.module.css` (the AI player's menu). Remove
that line from each; both then inherit 16px. The fields grow by 3px in height,
and still fit at 320px. Every other field is 16px already: the two searches and
the bid were measured, and the fields of the create and rename dialogs and of a
locked game's code inherit the body's size in their CSS.

**Dialog.** `ConfirmDialog` uses `controls.danger` in place of
`controls.button` when `danger` is set. Pass it from the "Delete game" dialog
in `web/src/lobby/GameCard.tsx`. In `web/src/game/RoomButtons.tsx`, pass it
through `ConfirmedButton`: always from `DeleteButton`, and from `LeaveButton`
when `body` is `pregameLast` or `startedLast`.

**Score sheet control.** In `.board .history` of
`web/src/table/Scoreboard.module.css`, set `top: calc(-1 * var(--space-1))` and
`padding: var(--space-1) var(--space-3)`. It measured 29px high against 21px,
ending above the first row's rule. The rule's comment says "no taller than the
caption's text" and must change. The guide and Game Over show the same
component.

**Guide.** At 320px `.trick` shrinks to 206px but its cards, placed by fixed
lengths, do not, so the last ends at 321px. In
`web/src/guide/GuidePage.module.css` keep the width of `.trick` and replace its
height by the same proportions as an `aspect-ratio` (264 / 84). In `TrumpTrick`
(`web/src/guide/GuidePictures.tsx`) give each card its place and width as a
share of the trick (68/264 a step, 60/264 a card) and a height of 100%. It
measured 206px by 66px at 320px, in en-GB and fr-FR, and unchanged at 1280px.
The fault itself was the same 1px in all five languages.

**Room.** The cause is not the table. `MoveAnnouncer`'s wrapper has no height
and stands after the room, and the hidden 1px line hangs below it. Add
`bottom: 0` to `.hidden` in `web/src/game/MoveAnnouncer.module.css`, so that it
ends where the wrapper is. The document measured 800px in a window of 800px,
against 801px.

**Texts.** Name `src/app/app.test.tsx` in both.

### Tests

- Unit, from criteria 2 to 4: compare the confirm button's classes with
  `controls.danger`, as `web/src/game/deleteGameLook.test.tsx` does for its
  tile, on `renderApp`.
- Browser, in `web/e2e/pages.spec.ts`, since jsdom lays nothing out: one new
  test, with a person of its own, for criteria 1, 5, 6 and 7. It opens the
  guide in en-GB, measures the trick and its cards at the default width, then
  checks at 320px that nothing scrolls sideways; reads the font size of the
  fields in settings and of the AI player's menu in setup, and measures
  setup's height; then starts a game with three AI players, as
  `web/e2e/dialogFocus.spec.ts` does, and measures the document and the control
  while bidding. A new file would need another worker in
  `web/e2e/playwright.config.ts`, so it goes in this one.

This unit changes nothing that calls for `scripts/test e2e` locally, so CI runs
the browser test first. Before that, look at each layout fix by hand in
Chromium on `just dev`, at 320px, 390px and 1280px wide. By hand too, and
recorded in Notes, is what the browser test leaves out: the guide's
`scrollWidth` at 320px in each of the five languages; the computed font size of
the fields that test does not visit; and the height at Game Over, on
`/games/<id>` of a finished game (the gallery at `/dev/gameover` does not draw
the announcer).

## Open questions

None.

## Tasks

- [ ] Correct the two texts that name `src/App.test.tsx`.
- [ ] Make the four layout fixes: fields, score sheet control, guide, room.
- [ ] Add `danger` to `ConfirmDialog` and pass it from the deletes and from a
      leave that deletes.
- [ ] Have the test engineer write the unit tests, then plant faults as
      `docs/testing.md` says.
- [ ] Write the browser test.
- [ ] Look at the layout fixes by hand in Chromium.
- [ ] Add to `.claude/rules/web.md`, at the trap about hidden text: a
      positioned ancestor with no height, last on the page, still lets the
      text add to the page's height.
- [ ] In `docs/open-work.md`, replace "Small ones" by an item of its own for
      the languages, and leave the table on a phone last. The item says: load
      only the chosen language's messages, about 49 KB less, compressed, for a
      page in en-GB; it needs a design for what shows while a language loads
      and when it fails to; and keeping en-GB in the page as the fallback, with
      the other four fetched as files, is the approach to weigh first (about
      37 KB less for a page in another language).
- [ ] Run `scripts/lint` and `scripts/test frontend --unit`, then the
      `code-reviewer`, then `scripts/vuln` and `scripts/generate --check`.

## Notes
