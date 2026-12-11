# Front end: the rest of step 7

Step 7 is the front end, planned as eight steps. The first four are merged:
the layout function, the app's foundations, the live-state object and the
read-only table, described in `docs/table-layout.md`, `docs/web-app.md`,
`docs/live-state.md` and `docs/game-room.md`. This file holds what is left.

Read before working here: the decisions D-05, D-33 to D-37, D-39 and D-42,
with D-19 and D-20 for the connection and errors. Read
`docs/rewrite/v2-reference/v2-behaviour-ui.md` when work reaches its area.

Each step has its own branch and pull request. Propose its approach before
building it.

## The steps left

5. **Moves.** Next; its approach has not been proposed. Bids, the trump
   choice and card play, with the pending action laid over the server's
   state (D-34), and play by keyboard (D-37).
   - The cards are `role="img"`; this step makes the playable ones
     controls.
   - `LiveGame` exposes only the server's state. Whether the stream is
     live is reported to the indicator alone. If resending a pending move
     after a reconnect (D-34) needs it, add it here.
   - The live-state scenarios with moves (a reconnect on the user's turn, a
     move made while offline) belong here (D-39).
6. **Pauses and the displayed moment** (D-35): the pauses, the last trick
   (held at the end of a round and in its own panel), a spectator catching
   up, the round history. It uses the default pause settings until
   settings exist.
7. **Setup and Game Over,** then the complete game in a real browser
   (D-41), with the real-browser scenarios of D-39. The two-instance part
   runs on the staging stack, with Caddy, from the ninth pull request of
   step 6; how is to be discussed when it is reached. The browser test can
   sign its players in as `docs/sign-in.md` shows.
8. **The lobby lists, the history, settings, admin and the guide.** Needs
   the seventh and eighth pull requests of step 6. Add TanStack Query here
   (D-34). It may be split when reached.
   - The user stream's list of waiting games is held in a local variable
     in `createApp`, and nothing shows it. Expose it to components here,
     so the lobby can mark which of "my games" are waiting.
   - The lobby's five finished games come from `ListFinishedGames`
     (`docs/api.md`), fetched when the lobby opens and not refreshed while
     it shows (D-26). The history page pages through the same call.

## Open in any step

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
