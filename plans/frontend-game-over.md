# Game Over: the finished game's page, and the abandoned game's

The front end's seventh step is done as three units, each with its own
branch and pull request:

1. Setup and the room's actions (done).
2. **Game Over** (this plan): the finished game's page with its statistics,
   and the abandoned game's page.
3. The complete game in a real browser on two backends, then the
   network-fault scenarios.

## Goal

A finished game shows a page in place of today's one line: who won, how
each player did over the game, the final scores with the round history,
and a way home. An abandoned game shows a page in the same style: that it
was abandoned and who was at the table. An admin can delete either game
from its page. The pages use only what the snapshot says; this unit
changes nothing in the back end.

Read first: `docs/game-room.md`, `docs/web-app.md`, `docs/table-rules.md`
("After the start"), and in `proto/nommie/v1/game.proto` the messages
`GameSnapshot`, `GameProgress`, `RoundResult`, `FinishedState` and
`AbandonedState`. Read `web/src/game/Setup.tsx` with its stylesheet and
`web/src/dev/SetupGallery.tsx`: the new pages follow their patterns. v2's
Game Over is described in sections 1.3 and 7.5 of
`docs/rewrite/v2-reference/v2-behaviour-ui.md`; its source is
`../nommie-v2/apps/frontend/app/game/[gameId]/_components/game-room/GameOverStats.tsx`
and `../nommie-v2/apps/frontend/lib/game-room/game-stats.ts`. Its look is
the starting point; copy none of its code, and none of its derivations,
which worked backwards from scores.

## Acceptance criteria

Criteria 1 to 9 are shown by unit tests of `gameStats`. The rest are shown
by tests that run the whole app on the fake server (`renderApp`,
`createFakeServer`), send snapshots on a driven stream as
`web/src/game/gameRoom.test.tsx` does, act as a person does and read the
page by role and by the en-GB text of a message. Message keys are given in
"Binding". "The viewer" is the signed-in person. "Display order" is the
four seats in the order of play starting from the seat
`standingSeat(snapshot)` returns: the viewer's seat, else the seat they
left, else seat 1.

### The statistics (`gameStats`)

For a `GameProgress` whose `completed` holds the game's rounds:

1. `rounds` is the number of completed rounds.
2. Each seat's `finalScore` is its entry in `totals`.
3. Each seat's `bidsMade` is the number of rounds whose `made` entry for
   the seat is true. Nothing is worked out from bids, tricks or scores.
4. Each seat's `accuracyPercent` is `bidsMade / rounds × 100` rounded to
   the nearest whole number (`Math.round`), and 0 when there are no
   rounds. Example: 2 made of 3 rounds is 67.
5. Each seat's `roundsWon` is the number of rounds in which its entry in
   `scores` is above 0 and no seat's is higher. Two seats level at the top
   of a round both count it; a round in which every seat scored 0 counts
   for nobody.
6. Each seat's `totalTricks` is the sum of its entries in `tricks`, and
   its `biggestRound` the largest of its entries in `scores` (0 with no
   rounds).
7. `commonTrumps` holds every `Trump` chosen in the most rounds, and
   `commonTrumpCount` that number. Several level are all listed, in this
   order: spades, hearts, clubs, diamonds, no trumps. With no rounds the
   list is empty and the count 0.
8. `topChoosers` holds every seat that is `trump_chooser` of the most
   rounds, in seat order from seat 1, and `topChooserCount` that number.
   With no rounds the list is empty and the count 0.
9. `seats` holds four entries, for seats 1 to 4 in that order, whatever
   the viewer's seat.

### The finished game's page

10. A finished game shows the Game Over page and not the line
    `game.finished`, which no longer exists: a level 1 heading with the
    game's name, above it the line `gameOver.kicker`, and under it
    `gameOver.description` with the number of completed rounds (for a
    game of 3 completed rounds, "All 3 rounds played. Here’s how the
    table did."). No list named `table.seats` is on the page.
11. When the last round's hold ends over a finished snapshot, the page
    shown is the Game Over page. (Today's test of this is "shows the
    finished game's room when the hold ends" in
    `web/src/game/heldTable.test.tsx`; it is changed to expect the
    kicker.)
12. The winners are the seats the snapshot lists in `winners`, never
    worked out from scores. With one winner the header has a chip
    labelled `gameOver.winner` holding that player's name; with two or
    three, labelled `gameOver.winners`, holding each name in display
    order. A snapshot whose `winners` disagree with `totals` still shows
    the seats in `winners`.
13. When all four seats are winners, or `winners` is empty, there is no
    chip, and no player card is marked as a winner.
14. A name on the page is the seat's name as the table gives it
    (`seatNames`), shown by `PlayerName`: the viewer's own with the "you"
    marker (`table.you`), an AI's with the "AI" marker (`table.ai`).
15. A list named `gameOver.stats.playerStats`, under a level 2 heading of
    the same text, has four items in display order. Each item holds the
    player's name, their final score, and four labelled figures:
    - `gameOver.stats.bidAccuracy`: the percentage as
      `gameOver.stats.percent` ("67%") and the count as
      `gameOver.stats.fraction` ("2/3");
    - `gameOver.stats.roundsWon`;
    - `gameOver.stats.totalTricks`;
    - `gameOver.stats.biggestRound`.
    The figures are those of criteria 2 to 6 for that seat.
16. A winner's item holds the text `gameOver.stats.winner`, and no other
    item does, except as criterion 13 says.
17. A tile labelled `gameOver.stats.mostCommonTrump` names the trump
    chosen in the most rounds, as `gameOver.trump` gives it ("Spades",
    "No trumps"), followed by `gameOver.stats.times` with the count
    ("(2×)"). Several level are all named, in the order of criterion 7,
    joined by the locale's list format ("Spades, Hearts" is not required
    word for word: each name is present and the count appears once).
18. A tile labelled `gameOver.stats.mostBidWins` names the player who
    chose the trump in the most rounds, shown as criterion 14 says,
    followed by `gameOver.stats.times` with the count. Several level are
    all named, in display order, with the count once.
19. With no completed rounds neither tile is shown; the four player cards
    still are, with every figure 0.
20. The page has the scores table (`table.scores`) with each seat's total,
    and the "History" button (`table.history.button`), which opens the
    round history listing every completed round, as on the table.
21. The page has a "Leave" button (`room.leave.button`). Pressing it goes
    to the home page, opens no dialog and calls nothing on the server,
    for a seated viewer and for anyone else.
22. An admin (`User.admin`) sees "Delete game" (`room.delete.button`);
    nobody else does, the host included. It asks first with the same
    dialog as on the table. Confirming calls `DeleteGame` once with the
    game's id and the latest version; on success the page goes home and
    shows no "was deleted" notice. Cancelling closes the dialog, calls
    nothing, and returns the focus to the button.
23. A finished snapshot that carries no `game` shows the line
    `game.unknown` with the link home, and nothing else.

### The abandoned game's page

24. An abandoned game shows, in place of the line `game.abandoned`, which
    no longer exists: a level 1 heading with the game's name, above it the
    line `abandoned.kicker`, and under it `abandoned.description`.
25. A list named `abandoned.table`, under a level 2 heading of the same
    text, has an item for each occupied seat the snapshot sends, in
    display order, each a name as criterion 14 says. An AI that played
    for someone who left reads "AI for Kim" with the AI marker. When no
    seat is occupied, whether the snapshot sends no seats or four free
    ones, there is no list and no heading for it.
26. The page has "Leave" and, for an admin only, "Delete game", behaving
    as criteria 21 and 22 say. Neither page has a "Take your seat back"
    button (`room.seatBack.button`), whatever the snapshot's viewer.
27. A game the page first receives as abandoned, and a game that turns
    abandoned while the table shows, both show this page at once, with no
    hold. (Today's tests "starts from a game abandoned" and "starts to a
    game abandoned: the message shows at once" in
    `web/src/game/holds.test.tsx` are changed to expect the kicker.)

### Both pages

28. While a room action is in hand, "Delete game" and the dialog's
    confirm button are disabled; "Leave" is not.
29. Every message key used exists in all five locales
    (`web/src/i18n/messages.test.ts` already checks that the files hold
    the same keys).

## Decisions

None is marked "ADR": each is a choice of what one page shows, cheap to
change, and the code makes it plain.

1. **The heading is the game's name, under a kicker,** as on the setup
   screen ("Game complete" over "Sam’s game"). Reason: one pattern for
   the room's pages, and a finished game opened later from a link says
   which game it is. Rejected: v2's title "Game complete" alone, which
   names no game.
2. **A tie in a highlight tile names everyone level.** Reason: naming one
   of two equal players reads as a mistake to the other. Rejected: v2's
   rule (the first trump met; the lowest seat), which is arbitrary.
3. **The abandoned game has a page in the style of Game Over:** the
   heading card, who was at the table, "Leave", and an admin's "Delete
   game". Reason: one look for both ended games, and an admin deciding
   whether to delete sees whose game it was. Rejected: keeping the one
   line with a delete button added. The rule that a started game is kept
   as abandoned when its last human leaves is not changed here.
4. **The statistics are v2's less "perfect rounds",** which repeats bid
   accuracy: bid accuracy, rounds won, total tricks, biggest round, most
   common trump, most bid wins. They are counted from what each
   `RoundResult` states (`made`, `tricks`, `scores`, `trump`,
   `trump_chooser`), never backwards from totals, and hold no rule of the
   game: whether a bid was made is the server's `made`.
5. **The number of rounds in the description is the number completed,**
   not a constant.
6. **Winners are the snapshot's `winners`.** The page does not work them
   out. When all four are winners, or none is listed, nothing is marked:
   no chip and no ribbon. Reason: the scores table already highlights nobody when every
   seat is level, and "Winner" on all four says nothing. Rejected: v2
   dropped the chip but kept four ribbons.
7. **Seats are in display order everywhere on both pages** (player cards,
   winners, top choosers, the abandoned table), as the scores are, and
   not v2's order from seat 1. Reason: the viewer finds themselves first,
   and every list of one page agrees.
8. **The round history stays behind the "History" button,** in the
   existing dialog. Reason: v2's look, and `Scoreboard` is reused
   unchanged. Rejected: the sheet inline under the statistics, which
   would put 26 rounds on the page.
9. **"Leave" keeps its word and goes home.** It is the button the last
   round's hold shows at the same place just before, so the page does not
   rename it. Nobody can leave a game that is over, so it never asks.
10. **Only an admin deletes a game that is over.** The server refuses the
    host (`GAME_OVER`), so the host is shown no button.
11. **A finished snapshot with no `game` is treated as a phase the page
    does not know.** The server never sends one; the page must not crash
    on it.
12. **The pages use no services,** as `Setup` does: everything they do
    goes through the props they are given, so the gallery can show them.
13. **A gallery page, `/dev/gameover`,** shows both pages at several
    widths, as `/dev/setup` does, so the look can be judged without
    playing a game to its end.

## Affected

### Binding

**`web/src/game/gameStats.ts`** (new), a pure module with no React:

```ts
export interface SeatStats {
  readonly seat: Seat;
  readonly finalScore: number;
  readonly bidsMade: number;
  readonly accuracyPercent: number;
  readonly roundsWon: number;
  readonly totalTricks: number;
  readonly biggestRound: number;
}

export interface GameStats {
  readonly rounds: number;
  /** Seats 1 to 4, in that order. */
  readonly seats: readonly SeatStats[];
  readonly commonTrumps: readonly Trump[];
  readonly commonTrumpCount: number;
  readonly topChoosers: readonly Seat[];
  readonly topChooserCount: number;
}

export function gameStats(game: GameProgress): GameStats;
```

`Seat`, `Trump` and `GameProgress` are those of
`web/src/gen/nommie/v1/game_pb`. A list of `RoundResult` shorter than four
entries reads as 0 or false for the missing seats; a `trump_chooser` of
`SEAT_UNSPECIFIED` and a `trump` of `TRUMP_UNSPECIFIED` are not counted.

**`web/src/game/GameOver.tsx`** (new) exports two components that use no
services:

```ts
export function GameOver(props: {
  snapshot: GameSnapshot;
  /** The finished state's progress. */
  game: GameProgress;
  winners: readonly Seat[];
  user: User;
  control: RoomControl;
}): ReactNode;

export function Abandoned(props: {
  snapshot: GameSnapshot;
  seats: readonly Occupant[];
  user: User;
  control: RoomControl;
}): ReactNode;
```

**`web/src/game/GameRoom.tsx`:** the `finished` case shows `GameOver`
when the state has a `game`, and `Message text="unknown"` when it has
none; the `abandoned` case shows `Abandoned`. `Message` loses "finished"
and "abandoned". Nothing else in the room changes: the hold over a
finished snapshot, `TableActions`, `RoomButtons`, `PlayView`, the display
object and the room actions stay as they are.

**Reused unchanged:** `Scoreboard` (with its "History" button and
`RoundHistory`), `PlayerName`, `seatNames` with `useNameWords`,
`seatViews`, `historyOf` and `standingSeat` of
`web/src/table/tableModel.ts`, `LeaveButton` (with `body={null}`) and
`DeleteButton` of `web/src/game/RoomButtons.tsx`. `Scoreboard` keeps its
own highlight, from totals; the chip and the ribbons follow `winners`.

**Messages,** in all five files under `web/src/i18n/messages/`. Remove
`game.finished` and `game.abandoned`. Add, with this en-GB text:

| Key | en-GB |
|---|---|
| `gameOver.kicker` | Game complete |
| `gameOver.description` | `{rounds, plural, one {The # round is played.} other {All # rounds played.}} Here’s how the table did.` |
| `gameOver.winner` | Winner |
| `gameOver.winners` | Winners |
| `gameOver.trump` | `{trump, select, clubs {Clubs} diamonds {Diamonds} hearts {Hearts} spades {Spades} other {No trumps}}` |
| `gameOver.stats.mostCommonTrump` | Most common trump |
| `gameOver.stats.mostBidWins` | Most bid wins |
| `gameOver.stats.times` | `({count}×)` |
| `gameOver.stats.playerStats` | Player stats |
| `gameOver.stats.winner` | Winner |
| `gameOver.stats.bidAccuracy` | Bid accuracy |
| `gameOver.stats.percent` | `{value}%` |
| `gameOver.stats.fraction` | `{made}/{rounds}` |
| `gameOver.stats.roundsWon` | Rounds won |
| `gameOver.stats.totalTricks` | Total tricks |
| `gameOver.stats.biggestRound` | Biggest round |
| `abandoned.kicker` | Game abandoned |
| `abandoned.description` | This game ended when its last player left. |
| `abandoned.table` | At the table |

The other four locales translate these in the manner of their existing
messages; `abandoned.description` takes each locale's present text of
`game.abandoned`. `gameOver.trump` is passed `spades`, `hearts`, `clubs`
or `diamonds` (what `trumpSuit` of `web/src/table/cards.ts` returns) and
`none` for no trumps.

**The roles the tests read:** the game's name is the page's one `h1`; the
player cards are the items of a list whose accessible name is
`gameOver.stats.playerStats`; the abandoned table is a list whose
accessible name is `abandoned.table`; each highlight tile is a group
(`role="group"`) whose accessible name is its label; the winner chip is a
group whose accessible name is `gameOver.winner` or `gameOver.winners`.
In a player card each figure is a term and its value (`dt`/`dd`), so a
test finds a figure by its label within the card. Symbols and the
accuracy bar are decoration, hidden from screen readers.

**Must not change:** any file under `internal/`, `proto/` or
`web/src/gen/`; the behaviour of the hold over the game's last round; the
table's "Leave" over a finished snapshot.

**Existing tests that change,** to be named to the test engineer, each
only as said here:

- `web/src/game/gameRoom.test.tsx`: the `it.each` "shows the %s message
  in place of the table" keeps its `unknown` row, and gains a row for a
  finished state with no `game` (criterion 23); its `finished` and
  `abandoned` rows go, replaced by the new tests.
- `web/src/game/heldTable.test.tsx`: "shows the finished game's room when
  the hold ends" (criterion 11) expects `gameOver.kicker` in place of
  `game.finished`, and the "Leave" button in place of the link
  `game.home`, which the Game Over page does not have.
- `web/src/game/holds.test.tsx`: "starts from a game abandoned" and
  "starts to a game abandoned: the message shows at once" (criterion 27)
  wait on `abandoned.kicker` in place of `game.abandoned`.
- `web/src/game/tableActions.test.tsx`: "are not drawn over an abandoned
  game, which no hold can show the table over" is deleted. The abandoned
  page now has buttons of its own, and criterion 26 says which.

New tests go in `web/src/game/gameStats.test.ts` and
`web/src/game/gameOver.test.tsx`.

### Suggested shape

None of this has been compiled or run.

- **`gameStats`:** one pass over `game.completed`, with four counters for
  each seat, a count for each `Trump` and each chooser. The order of
  `commonTrumps` is a constant list: `Trump.SPADES`, `HEARTS`, `CLUBS`,
  `DIAMONDS`, `NONE`.
- **`GameOver`:** build the names with
  `seatNames(game.seats, useNameWords())`, then the seats with
  `seatViews(snapshot, game, names, facts)` where `facts` is neutral:
  `dealer: Seat.SEAT_UNSPECIFIED`, `toAct: null`, four null `bids`,
  `won: null`, `winner: null`, `results: null`. That gives display order,
  names, the viewer and totals in one list; `historyOf(game, seats)`
  gives the rounds for `Scoreboard`. Look each seat's `SeatStats` up by
  `seat - 1`.
- **Layout,** in `web/src/game/GameOver.module.css`, after
  `Setup.module.css`: the page is a column of at most `--page-width`; the
  header card (kicker, `h1`, description, chip) spans it; below, the
  statistics and an aside wrap side by side on each part's least width
  (the aside about 320 px, v2's width), never on the window's width. The
  aside holds `Scoreboard` in a card and, under it, the buttons, laid out
  as `TableActions.module.css` does. The two highlight tiles and the four
  player cards are each a grid that takes two columns where two fit
  (`repeat(auto-fit, minmax(…, 1fr))`). A player card: the name and the
  final score on one line, the score large and in the accent colour; four
  small tiles in two columns; the accuracy tile has a thin bar filled to
  the percentage; a winner has an accent border and a corner ribbon. Use
  the tokens of `web/src/styles/tokens.css` and `--color-winner` for the
  chip; add no colour without a token. The trump tile shows the suit
  symbols (`suitSymbol`) in the suits' colours, as `GameStatus` does, and
  a dash for no trumps; the bid-wins tile a star.
- **Joining names:** `useFormatter().list(...)` of use-intl joins the
  trumps' names; the choosers are `PlayerName` elements, which
  `list` accepts as rich values, or are joined with the locale's
  separator taken from `Intl.ListFormat(...).formatToParts`.
- **`Abandoned`:** `seatNames(seats, useNameWords())`, the four seats in
  display order by the same stepping `seatViews` uses (export
  `seatAfter` from `tableModel.ts`, or step inline), free seats skipped;
  `viewer` is `seat === snapshot.viewer?.seat`. It shares the header card
  and the buttons with `GameOver`: one small `OverHeader` and one
  `OverActions` in the same file.
- **`OverActions`:** `<LeaveButton control={control} body={null} … />`
  and, when `user.admin`, `<DeleteButton control={control} … />`.
- **Gallery:** `web/src/dev/GameOverGallery.tsx` after
  `SetupGallery.tsx`, loaded in `web/src/main.tsx` behind
  `import.meta.env.DEV` at `/dev/gameover`, with a `RoomControl` that
  does nothing. Fixtures, built with `finishedGame` and `roundResult` of
  `web/src/test/gameSnapshots.ts`: one winner who is the viewer; two
  winners; all four level; 26 rounds seen by an admin who is a
  spectator; ties in both highlight tiles; abandoned with an "AI for"
  seat; abandoned seen by an admin. `gameSnapshots.ts` has no builder for
  an abandoned game: add `abandonedGame(options)` there. Its options are
  `seats?: readonly Occupant[]` (default `DEFAULT_SEATS`; a free seat is
  an `Occupant` with no kind, `create(OccupantSchema, {})`; `[]` sends
  no seats), `viewer?: Seat`, `awayFrom?: Seat` and `version?: bigint`, the last
  three as `TableOptions` has them. The game's name is "Sam’s game", as
  in the other builders.
  `scripts/check-prod-build` must still pass.

## Open questions

None.

## Tasks

- [ ] Add `abandonedGame` to `web/src/test/gameSnapshots.ts`.
- [ ] Add the messages to all five locales; remove `game.finished` and
      `game.abandoned`.
- [ ] `gameStats`.
- [ ] `GameOver` and `Abandoned` with their stylesheet; the `finished`
      and `abandoned` cases of `GameRoom`.
- [ ] The gallery at `/dev/gameover`; look at every fixture at 320, 480
      and 900 px and a wide window in a browser, in the light and dark
      schemes and in German, and note under "Open in any step" of
      `docs/setup/frontend-stream.md` anything to judge by eye.
- [ ] Request the tests from the test engineer, from the acceptance
      criteria and "Binding", naming the existing tests listed there;
      check its diff; plant faults.
- [ ] `docs/game-room.md`: the room's table of views (finished and
      abandoned each get their page; a finished state with no progress
      joins the unknown phase), a section for each page, the last
      sentence of "What a round hold shows", "The room's actions" where
      it says what remains once the game is over, the gallery, and
      `abandonedGame` under "Testing".
- [ ] `docs/rewrite/decisions.md`: delete the line on an admin deleting
      from the finished and abandoned games' pages under "Pregame: the
      host, and how games end early", the line on opening a finished game
      under "Finished games" (and "Game Over" from that list's opening
      words), and the "Game over" lines under "Interface details changed
      from v2". Under "The game room" of the front end's structure,
      change "exactly one of three components: Setup (pregame), Table
      (bidding, trump choice, play) or Game Over (finished)" to four,
      adding the abandoned game's page. Keep what is not built and the
      deferred items.
- [ ] `docs/setup/frontend-stream.md`: Game Over done, the browser unit
      next, and anything learned the hard way.
      `docs/setup/handover-to-claude-code.md`: the front end's status
      line and the order of work.
- [ ] `scripts/generate` twice (the second changes nothing),
      `scripts/test`, `scripts/test backend --integration`,
      `scripts/lint`, `scripts/vuln`; then the code review.

## Notes
