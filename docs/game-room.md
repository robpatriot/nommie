# The game room

The page a game is played on: its rules that no one file holds. The room is
in `web/src/game` and the table's components in `web/src/table`; their
comments say what each part shows. Where everything on the table goes is in
`docs/table-layout.md`, and how the game is kept current in
`docs/live-state.md`.

- A game keeps one address for its whole life, `/games/$gameId`. The phase is
  the server's, and the room has no address of its own for it.
- **The page holds no rule of the game.** It shows what the snapshot says:
  the bids with the reason for each refused, the trumps and the playable
  cards. It never works out whose turn is next, who wins a trick or what
  phase follows. A pending move is laid over the version it was made on, and
  shows the move alone.
- The page names no AI player itself: it offers what the snapshot offers.
- A move the server accepts raises no toast, and nor does a room action: what
  is on screen confirms it. Once a game is over, "Leave" calls nothing, and
  only an admin may delete it.
- The code of a locked game may come in the address, as `?code=`. It leaves
  the address, and the browser's history, once it has been used, but stays
  when the person turned out to be signed out, so that sign-in returns them
  with it.

## The displayed moment

When a trick completes, the page holds it on the table for a pause before
showing what came next. The pause is the page's alone and never holds up
the game: the server's state may run ahead of what a paused page shows.
`web/src/live/display.ts` decides it, and `web/src/table/heldModel.ts` what
it shows.

- **When a trick is held.** Only when the page was up to date and exactly
  one trick has completed since. A trick that did not end its round is a
  *trick hold*; the trick that ended a round, the game's last included, a
  *round hold*. The first snapshot a page receives is never held. A page
  further behind goes straight to the latest: replaying each missed trick
  would be a nuisance.
- **How long.** The pause length of the person's settings. With the pause
  after each trick off there are no trick holds, with the pause at the end
  of each round off no round holds, and with a length of 0 neither. The
  settings in force when a hold would start decide it: a change applies from
  the next hold.
- **What ends it.** Its timer; a pointer press anywhere; a key, except
  Tab, Shift, Control, Alt and Meta alone or any key with Control, Alt or
  Meta down, so moving the focus and browser shortcuts do not make the
  table jump; and the viewer's own move. A press or key still does what
  it was for. Snapshots that arrive during a hold change nothing on screen
  and do not move its end.
- **A trick hold** shows the snapshot that completed the trick. When the
  latest has the viewer leading the next trick of the same round, their hand
  is live, so that they can play at once.
- **"Pausing…"** is the one text during a hold that reflects the latest and
  not the held moment: it explains why the hand of a viewer who is to act is
  not live.
- **A round hold** shows the round that ended, from the completed round and
  `last_trick`. The next round's cards and the bid panel wait until it ends,
  so that a new hand of another size does not rearrange the table under the
  held trick.

## What a screen reader hears

`web/src/table/announcer.ts` decides what is said and when, and
`web/src/table/moves.ts` reads the moves from the difference between two
tables shown.

- **One live region speaks for the game.** Nothing else in the room may be
  one: a second would speak over the moves. Errors are toasts, and stay
  alerts.
- **It says only what the table shows,** so it waits for a hold to end as the
  table does. A move missed on screen is not said either.
- **Moves are gathered,** since AI players make several within milliseconds,
  and are said at once when the viewer may act.
- The viewer's own moves are not said back to them.

## Playing from the keyboard

- When the viewer's turn comes, the focus goes to its control: always to the
  bid's field, which everyone types in, and to the trumps or the first
  playable card only if nothing else has it and the person last
  worked the page with the keyboard (`offerFocus` in `web/src/app/focus.ts`).
  A browser shows its ring on what a script focuses in a page just loaded,
  and does not say who wants one or who uses a screen reader.
- With card confirmation on, a press by pointer on the chosen card puts it
  back, while a press from the keyboard plays it, so that a card can be
  played without leaving the hand.
- In the setup room every button is disabled while an action is in hand, and
  a browser takes the focus from a disabled button. `useKeptFocus` gives it
  back, or to the game's name when the button has gone.

## The galleries

`/dev/table`, `/dev/setup`, `/dev/gameover`, `/dev/history`, `/dev/stats`,
`/dev/admin` and `/dev/messages` show each screen in many situations, with no
server and no sign-in, in a development build only.
`scripts/check-prod-build` fails if a module under `web/src/dev` reaches a
production build.

- `?fixture=<id>&width=<px>` shows one frame alone, for a screenshot; the
  table takes `&height=<px>` and `&confirm=off` too. `&locale=`, `&theme=` and
  `&scheme=` choose the look.
- So that a gallery can show it, a screen takes what it shows and does as
  props and uses no services.

## Testing

In a test, a press by a pointer is a click with `detail: 1`, and a key on a
button one with `detail: 0`, as in a browser: the page tells them apart by
it.
