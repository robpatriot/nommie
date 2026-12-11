# Pauses and the displayed moment

The sixth step of the front end (`docs/setup/frontend-stream.md`, step 6),
with a small addition to the API that it needs.

## Goal

When a trick completes, the page holds it on the table for a short pause,
with the winning card and the winner's seat marked, before showing what
came next. When a round completes, it holds the round's last trick the
same way and marks each seat with whether the bid was made and the points
scored. While a trick is held, everything on screen shows that moment and
not the latest state received. The step also adds the "Last trick" panel
and the round history.

The pause is local to one page. It never holds up the game: the server's
state may run ahead of what a paused page shows.

Terms used below:

- **latest:** the newest snapshot the page holds for the game.
- **hold:** a pause in progress. While one runs, the table shows a
  completed trick and not the latest.
- **trick hold:** a hold of a trick that did not end its round.
- **round hold:** a hold of the trick that ended a round, the game's last
  round included.
- **up to date:** no hold is running, so the page shows the latest.

## Acceptance criteria

Front-end criteria are shown by tests that run the whole app on the fake
server with the fake clock (`web/src/test/renderApp.tsx`), reading the page
by role and by en-GB text, unless a criterion names a pure function. "The
viewer" is the signed-in person the snapshot was made for. The default
pause settings apply unless a criterion says otherwise.

### The server

S1. Every `RoundResult` in a snapshot carries `hand_size`: the number of
cards dealt to each seat in that round. For the game's first completed
round it is 13.

S2. Every `RoundResult` carries `trump_chooser`: the seat that chose the
round's trump. It is the seat `TrumpSelection.WinningBidder` named for that
round: the highest bidder, and among equal highest bids the one who bid
earliest, bidding starting left of the dealer.

S3. Every `RoundResult` carries `made`, four booleans, the first being seat
1's: true exactly when that seat's tricks won equal its bid.

S4. A property over generated games: for every completed round of every
view, `HandSize` equals `engine.HandSize(Number)`, `Number` is the round's
place in the list counted from 1, `Made[seat]` equals
`Tricks[seat] == Bids[seat]`, and `Scores[seat]` is `Tricks[seat]` plus
`ExactBidBonus` exactly when `Made[seat]`.

S5. S1 to S3 are shown on a game read back from the database: an
integration test in `internal/api` (beside
`internal/api/finished_integration_test.go`) advances a stored game past
its first round with `storagetest.Advance`, calls `GetGame`, and checks
the three fields of the completed round against that round's dealer, bids
and tricks in the same snapshot. S4 is an engine test in
`internal/engine`.

### When a trick is held

H1. The first snapshot a page receives for a game is shown as it is, with
no hold, even if it has completed tricks.

H2. Trick hold. The page is up to date on a snapshot of a round being
played with `n` completed tricks. A snapshot of the same round arrives with
`n + 1` completed tricks, which does not end the round. The table then
shows the four cards of trick `n + 1` in the trick area, and not the cards
of the trick after it, even if the snapshot holds some.

H3. Round hold. The page is up to date on a snapshot of round `r` being
played with all but one of its tricks complete. A snapshot arrives in which
`r` rounds are completed and no trick of round `r + 1` is complete (round
`r + 1` being bid, awaiting its trump or being played) or the game is
finished. The table then shows the four cards of `GameProgress.last_trick`.

H4. A hold ends after the pause length (2 seconds by default) on the app's
clock. The page then shows the latest.

H5. A snapshot that arrives during a hold does not change what the table
shows and does not lengthen or shorten the hold. When the hold ends the
page shows the latest, with no further hold, even if another trick
completed meanwhile.

H6. No hold starts when more than one trick has completed since the
snapshot the page was up to date on: two or more tricks of the same round,
a round's end reached from further back than its last trick, a round's end
followed by a completed trick of the next round, or a change of more than
one round. The page shows the latest at once.

H7. No hold starts from or to a snapshot of a game that is in pregame or
abandoned, and none starts when the game is deleted or missing.

H8. With `betweenTricks` false there is no trick hold, and round holds
still happen. With `endOfRound` false there is no round hold, and trick
holds still happen. With `seconds` 0 there is no hold of either kind.

### What ends a hold early

E1. A pointer press anywhere in the document ends a hold at once, and
nothing stops the press from doing what it would have done. Tested in
T5's case: a press on a card that is a button during the hold ends the
hold and chooses that card. A press on something that was not a control
when pressed need do nothing but end the hold.

E2. A key press ends a hold at once, and the key still does what it would
have done. These do not end it: the keys Tab, Shift, Control, Alt and Meta,
and any key pressed while Control, Alt or Meta is down.

E3. The viewer making a move (a bid, a trump or a card) ends a hold at
once, before the move is sent.

### What a trick hold shows

T1. The card that won the held trick is marked as the winning card: the
card's image in the trick (the `role="img"` element `PlayingCard` draws,
whose accessible name is the card's spoken name) has that name followed by
", winning card", for example "Queen of hearts, winning card". No other
card of the trick has it.

T2. The winner's seat is marked: its seat item contains the text "Won the
trick", visually hidden or shown. No seat is marked as the one to act
(`aria-current`) during a hold.

T3. The status line of the side card reads "Kim won the trick" when Kim's
seat won, and "You won the trick" when the viewer's did.

T4. Each seat's tricks won includes the held trick.

T5. Playing through. During a trick hold, when the latest is the same round
being played, has no card in its current trick, and names the viewer as the
seat to act, the hand behaves as on any turn of the viewer's: the cards the
latest lists as playable are buttons, any it does not list are dimmed, the
strip's button reads "Play card", the "Any card" note shows when every card
is listed, and the first playable card takes the focus if nothing has it.
Nothing else says it is their turn: T2 and T3 still hold.

T6. "Pausing…". During a trick hold, when the latest is a round being
played, names the viewer as the seat to act, and T5 does not apply, the
strip's button reads "Pausing…" and is disabled, no card of the hand is a
button and no card is dimmed.

T7. During a trick hold in which neither T5 nor T6 applies, the strip's
button reads "Waiting for Kim", where Kim is the trick's winner, and is
disabled; for a seated viewer no card is a button and none is dimmed.

T8. When a trick hold ends and the latest names the viewer as the seat to
act in the round being played, the strip's button reads "Play card" and the
viewer's playable cards are buttons.

T9. The pills and the side card's facts (round, dealer, trump, bids) are
those of the round the held trick belongs to.

### What a round hold shows

R1. The winning card and the winner's seat are marked as in T1 and T2, from
the `winner` of `GameProgress.last_trick`.

R2. Each seat shows the bid and the tricks won of the round that ended,
from that round's `RoundResult`, and its result: a seat that made its bid
contains the text "Made bid" and one that did not "Missed bid", and each
shows the round's points as "+13" (the number from `scores`).

R3. The status line reads "Round 3 is over", with the number of the round
that ended.

R4. The pills and the side card's facts show the round that ended: its
number, its dealer, its trump, and its bids against its `hand_size`.

R5. A seated viewer's hand is empty and keeps its place: no card of the
next round shows. The strip shows no button.

R6. The bid and trump panel is not shown during the hold. When the hold
ends and the latest is a round being bid, the panel shows and the hand
holds the new round's cards.

R7. The scores show the totals of the snapshot that started the hold, which
include the round that ended.

R8. After the game's last round, the round hold shows as R1 to R7 over the
finished snapshot. When it ends, the room shows what it shows for a
finished game (today the line "finished" with a link home).

### The "Last trick" panel

L1. While the table is shown and the displayed round is being played
(holds included), a panel titled "Last trick" is at the head of the side
column. It is not shown while a round is being bid or awaits its trump.

L2. When up to date, the panel shows the four cards of the round's most
recent completed trick, each with the name of the seat that played it, in
the order played. The card that won it is marked as on the table (T1: the
same accessible name and the same ring). Before the round's first trick completes it reads "No
trick completed yet".

L3. During a trick hold the panel shows the trick before the held one, or
"No trick completed yet" when the held trick is the round's first.

L4. During a round hold the panel shows the trick before the round's last:
the most recent completed trick of the snapshot the page was up to date on
when the hold began.

### The round history

G1. The scores have a button "History". Pressing it opens a dialog titled
"Score sheet"; the focus moves into the dialog.

G2. The dialog lists each completed round (G6 says of which snapshot),
oldest first. For each: "Round 3", "11 cards" (its `hand_size`), "Dealer: Sam", the
trump's name with the chooser's name ("Hearts by Kim", "No trumps by
Kim"), and for each seat a cell. A cell's accessible text gives, in this
order: its bid ("Bid 3"), its tricks won ("Won 3"), "Made bid" or "Missed
bid" (from `made`), the round's points ("+13", from `scores`) and its
total after that round ("Total 27": the sum of its `scores` up to and
including that round). The chooser's column for that round is marked with
a star whose accessible name is "Chose trumps".

G2a. The cell has two forms, chosen by the sheet's own width and never by
the window's. Both carry the accessible text of G2; the tests read that
text and do not depend on the form.

- Wide, where the round's facts and four seat columns fit side by side:
  two lines, "Bid 3 · Won 3 ✓" then "+13   Total 27".
- Narrow: the round's facts on one line above its four cells ("Round 3 ·
  11 cards · ♥ by Kim · Dealer Sam"), and each cell three short lines of
  figures: "3/3 ✓", "+13", "27". A one-line key at the head of the sheet
  reads "Bid / won, points, total". The words of G2 are kept for screen
  readers, visually hidden.
- "✓" and "✗" are hidden from screen readers, which hear "Made bid" or
  "Missed bid".
- The row of the seats' names stays at the top of the sheet while its
  rounds scroll.

G3. The seats are in the order of play from the seat at the bottom of the
table, named as everywhere else (`PlayerName`).

G4. With no completed round it reads "No completed rounds yet".

G5. The dialog closes on its close button, on Escape and on a press on its
backdrop. The focus returns to the "History" button.

G6. The rounds listed are those of the snapshot the table is drawn from:
the latest when up to date, and during a hold the snapshot that started
it (`Hold.from`). So during a round hold the dialog includes the round
that just ended, and a snapshot arriving during a hold adds nothing to an
open dialog until the hold ends.

G7. The sheet fits a phone: in the gallery, the history's fixtures at a
width of 320 px show every round's facts and all four seats' cells with
no sideways scrolling. Checked by eye when the work is presented; no
automated test.

### Messages and checks

M1. Every new text is in all five message files with the same keys and
placeholders (`web/src/i18n/messages.test.ts` already checks this).

M2. `scripts/lint`, `scripts/test`, `scripts/test backend --integration`,
`scripts/vuln` pass, and a second `scripts/generate` changes nothing.

### v2's checklist

V1. Each of these lines of
`docs/rewrite/v2-reference/v2-test-scenarios.md` has a test, or is listed
in `docs/setup/frontend-stream.md` with the reason it no longer applies:

- "The Bidding view shows the phase title … 'Last round's final position'"
  (no longer applies: the seats show this round's bids, and the last trick
  is held for the pause, not for the whole of bidding);
- "When it is the viewer's turn but the table is in the post-trick pause …
  'Pausing...'" (T6; the immediate-play half is a later step);
- "Trick area always renders as a labelled region …" (the parts about a
  last trick shown between rounds: H3, R1);
- "The 'Show score history' button appears only when …" (no longer
  applies: nothing is fetched, so there is no loading state);
- "Score history is fetched once when the room view mounts …" (G2; nothing
  is fetched);
- "Stale history is refreshed on return …" and "If cached history ends at
  round 7 …" (no longer apply: the history is read from the snapshot).

## Decisions

D1. **The server states the hand size, the trump chooser and whether each
bid was made, for every completed round.** Each follows from a rule of the
game, and the page holds none. Rejected: working them out in the page
(the hand size from the round number or the tricks, the chooser from the
bids, "made" by comparing); and dropping the hand size and chooser from
the history.

D2. **The three facts are worked out by the engine when it makes a view,
and are not stored and not added to `engine.RoundResult`.** Storage builds
`RoundResult` from its rows (`internal/storage/load.go`), and no package
but the engine may hold a rule. The view gets a new type that embeds
`RoundResult`. Rejected: fields on `RoundResult`, which storage would have
to fill.

D3. **The displayed moment is worked out from snapshots alone.** The
stream may skip versions, so there is no queue of states one move apart.
A plain object per game, outside React and on the app's clock, holds the
latest snapshot and the hold in progress, if any. Rejected: keeping this in
a React component, which cannot be driven by the fake clock without
rendering and ties the pause to a component's life.

D4. **A trick is held only when the page was up to date and exactly one
trick has completed since. Further behind, the page jumps to the latest.**
A seated player cannot fall more than the current trick behind, because
the game waits for their card. A spectator who does fall behind, by
watching another game for a while, would find a replay of each missed
trick a nuisance. Rejected: showing each missed trick in order with only
the latest given the full pause, which `docs/rewrite/decisions.md` D-36
says today; that paragraph is rewritten in this unit.

D5. **When a hold ends the page shows the latest, with no further hold,**
even if a trick completed during it. Only a spectator can meet this.
Rejected: holding that trick next, which leaves a spectator permanently
behind a fast game.

D6. **A hold ends on its timer, on a pointer press, on a key press, or on
the viewer's own move.** A press or key still does what it was for. Tab and
the modifier keys alone do not end it, nor does a key with Control, Alt or
Meta down, so that moving the focus, switching windows and browser
shortcuts do not make the table jump. Rejected: the pointer alone, which
leaves a keyboard player no way to cut a pause short.

D7. **The round hold applies to the game's last round too,** over the
finished snapshot, and is built in this unit. Otherwise the final trick
would never be seen. Rejected: leaving it to the step that builds the Game
Over view.

D8. **During a round hold the viewer's hand is empty,** and the new round's
cards appear with the bid panel when the hold ends. The screen shows one
round at a time, and a new hand of another size does not rearrange the
table under the held trick. A press ends the hold for a player who wants
their cards at once. Rejected: showing the new hand during the hold, as v2
did.

D9. **Three pause settings, read from one constant of defaults in this
unit:** a length in seconds (2), a pause between tricks (on), a pause at
the end of a round (on). One length serves both. Settings themselves are a
later step, which replaces the source of the values and nothing else.

D10. **"Pausing…" exists only while a trick is held** and the latest names
the viewer to act without their being able to play through. It goes when
the hold ends, however it ends.

D11. **During a trick hold the next leader's hand is live, and nothing
else prompts them.** `docs/rewrite/decisions.md` D-35 says the next leader
may play through the pause "but the screen does not prompt them to". To
play, their cards and the strip's button must be controls; the seat's turn
mark and the status line are the prompts, and those stay on the held
trick. "Pausing…" (D10) is the one text during a hold that reflects the
latest and not the held moment: it explains why a hand is not live when
the others have already played. D-35 is reworded to say both, and to list
what ends a hold (D6). Rejected: a dead hand for the next leader until the
hold ends, which removes playing through; and "Waiting for …" in place of
"Pausing…", which would name a seat that is not the one being waited for.

D12. **The history is read from the snapshot's completed rounds.** Nothing
is fetched, so it has no loading or error state. It starts from v2's score
sheet: one row per round with its facts, and a cell for each seat.

D12a. **A cell of the history shows the bid, the tricks won, whether the
bid was made, the round's points and the running total,** where v2's
showed the bid and the total alone. The tick and the points are what
explain why a total moved, which is what a score sheet is opened to learn.
It has a form in words for a wide sheet and one in figures for a narrow
one (G2a). Rejected: v2's two facts alone; and one form for every width,
which is either too wide for a phone or too terse for a large screen.

D12b. **The "Last trick" panel marks the winning card,** as the table
does during a hold. v2's did not. A trick shown with no winner leaves the
reader to work it out from the trump.

D13. **No decision here needs a record in `docs/adr/`.** Each is cheap to
change or plain from the code. D1 follows the standing rule that the page
works nothing out; it does not introduce it.

## Affected

### Server

- `proto/nommie/v1/game.proto`: `RoundResult` gains
  `int32 hand_size = 6;`, `Seat trump_chooser = 7;` and
  `repeated bool made = 8;`, each with a comment in the style of its
  neighbours.
- `internal/engine/view.go`: a new type, and `GameView.Completed` changes
  from `[]RoundResult` to `[]CompletedRound`:

  ```go
  // CompletedRound is a completed round as a view shows it: its result,
  // and the facts about it that follow from the rules.
  type CompletedRound struct {
  	RoundResult
  	// Number is the round's number, from 1.
  	Number int
  	// HandSize is the number of cards each seat was dealt.
  	HandSize int
  	// TrumpChooser is the seat that chose the trump.
  	TrumpChooser Seat
  	// Made says whether each seat won exactly the tricks it bid.
  	Made [Seats]bool
  }
  ```

  `Game.gameView` fills it for each entry of `g.Completed`, whose place in
  the list gives its number.
- `internal/engine/state.go`: the rule in `TrumpSelection.WinningBidder`
  moves to an unexported function of the dealer and the four bids, which
  the method and `gameView` both call, so the rule is stated once.
- `internal/engine/apply.go`: `Playing.score` and `gameView` share one
  unexported function for "won exactly the number bid".
- `internal/api/snapshot.go`: `progress` maps the three new fields
  (`seatToWire` for the chooser).
- Generated code under `internal/gen` and `web/src/gen`, by
  `scripts/generate` only.
- `docs/api.md`: the paragraph beginning "A snapshot holds no account of
  what happened" says what a completed round carries.

Must not change: `engine.RoundResult`, any file under `internal/storage`
that is not a test, the database schema, and what any other message
carries.

### Front end

New files:

- `web/src/live/display.ts`: the pause settings, and the displayed moment.

  ```ts
  export interface PauseSettings {
    /** The length of a pause. 0 means no pause anywhere. */
    readonly seconds: number;
    readonly betweenTricks: boolean;
    readonly endOfRound: boolean;
  }
  export const DEFAULT_PAUSES: PauseSettings = {
    seconds: 2,
    betweenTricks: true,
    endOfRound: true,
  };

  /** A completed trick being held on the table. */
  export interface Hold {
    readonly kind: "trick" | "round";
    /** The snapshot that started the hold. It holds the trick shown. */
    readonly from: GameSnapshot;
    /** The snapshot the page was up to date on when the hold began. */
    readonly before: GameSnapshot;
  }

  /** What the page shows of a game: its state, and a hold if one runs. */
  export interface Displayed {
    readonly state: LiveGameState;
    readonly hold: Hold | null;
  }

  export interface Display {
    readonly get: () => Displayed;
    readonly subscribe: (listener: () => void) => () => void;
    /** Ends a hold, if one is running. */
    readonly endHold: () => void;
    readonly close: () => void;
  }

  export function createDisplay(
    game: LiveGame,
    deps: LiveDeps,
    pauses: PauseSettings,
  ): Display;

  /**
   * The hold a new snapshot starts, given the one the page was up to date
   * on, or null. Pure.
   */
  export function holdFor(
    before: GameSnapshot,
    next: GameSnapshot,
    pauses: PauseSettings,
  ): Hold["kind"] | null;
  ```

  `createDisplay` subscribes to `game`. On each change of the game's state:
  if a hold is running it keeps the hold and its timer and only takes the
  new state; otherwise, if the state before and the new one are both
  `ready`, it asks `holdFor`, and for a kind starts a hold with a timer of
  `pauses.seconds` on `deps.clock`. A state that is not `ready` ends any
  hold. `get` returns the same object until something changes, as
  `useSyncExternalStore` requires.

  `holdFor` returns:
  - `"trick"` when `pauses.betweenTricks`, `pauses.seconds > 0`, both
    snapshots are `playing` with the same `round.number`, and `next` has
    exactly one more entry in `tricks` than `before`;
  - `"round"` when `pauses.endOfRound`, `pauses.seconds > 0`, `before` is
    `playing` with `tricks.length === round.handSize - 1`, `next` is
    `bidding`, `trumpSelection`, `playing` with no entry in `tricks`, or
    `finished`, `next`'s `game.completed` has exactly `before`'s
    `round.number` entries, and `next`'s `game.lastTrick` is set;
  - otherwise null.
- `web/src/table/heldModel.ts`: `heldModel(hold, latest, names)` returns
  the `TableModel` of a hold. It reads `hold.from` and works out nothing:
  - trick hold: `from` is `playing`. The round's facts, bids, `tricksWon`,
    trump and totals are `from`'s. The trick shown is the last entry of
    `from.tricks`, its plays taken from its `leader` round, as `tableModel`
    takes the current trick's; its number is `from.tricks.length`. The hand
    is `from`'s. `playable` is the latest's when T5's condition holds, else
    null. `pausing` is T6's condition. The previous trick is the entry
    before the last, or none.
  - round hold: the result is the last entry of `from`'s `game.completed`
    and the trick is `from`'s `game.lastTrick`. The round number is the
    number of completed rounds, the hand size the result's `handSize`, the
    dealer, trump, bids and tricks won the result's; each seat's result is
    its `made` and its `scores` entry; the totals are `from`'s. The trick's
    number is the hand size. The hand is empty for a seated viewer and null
    for anyone else. `playable`, `bidOptions` and `trumpChoices` are null.
    The previous trick is the last entry of `before`'s `tricks`, or none.
  - in both, the phase is `"playing"`, no seat is to act, the seats'
    names, positions and the viewer are `from`'s, and `completed` is read
    from `from`'s `game.completed`.
- `web/src/table/LastTrickPanel.tsx` with its CSS module: the panel of L1
  to L4. The cards are placed by `placeTrick("cross", …)` in a box of
  `trickBoxSize("cross", …)` at a card width of 56 px, a constant in the
  file, with the jitter of the trick's round and number, so the trick
  looks as it did on the table. Each card's player is named with
  `PlayerName` beside the box on the card's side: above for top, below for
  bottom, left and right for the sides, cut short with an ellipsis where it
  does not fit.
- `web/src/table/RoundHistory.tsx` with its CSS module: the dialog of G1 to
  G7, in two components. `RoundHistory` is the shell: a native `<dialog>`
  opened with `showModal()`, its title and its close button. `RoundSheet`
  is everything inside it, and is the size container of its own layout, so
  that the gallery can show it alone at any width. The sheet's layout
  follows from its own width by a container query, with no set breakpoint in
  window sizes: where four seat columns and the round's facts fit side by
  side, one row per round as v2's score sheet; where they do not, each
  round's facts on a line above its four seats' cells. No column has a
  fixed least width.

Changed files:

- `web/src/live/games.ts`: `OpenGame` gains `display`. `createGames` becomes
  `createGames(api, toasts, deps, pauses)`, makes the display with each game, and closes it with
  the game. `send` calls `display.endHold()` before `moves.send`. A new
  `displayed(gameId)` returns the display's value, or
  `{ state: loading, hold: null }` (one constant object) for a game not
  open.
- `web/src/app/createApp.tsx`: `AppOptions` gains
  `readonly pauses?: PauseSettings`, defaulting to `DEFAULT_PAUSES`, passed
  to `createGames`. `web/src/test/renderApp.tsx` passes an option of the
  same name through.
- `web/src/game/useGame.ts`: `useDisplayed(gameId)` returns `Displayed` and
  a stable `endHold`, taking and releasing the game as `useGame` does.
  `useGame` is removed if nothing else uses it.
- `web/src/game/GameRoom.tsx`: reads `useDisplayed`. With a hold it shows
  `PlayView` whatever the latest's phase; without one it chooses by the
  latest's phase as now.
- `web/src/table/PlayView.tsx`: takes the hold. With a hold the model is
  `heldModel(...)` and no pending move is laid over it; without one it is
  as now. While a hold runs, an effect listens on `document` for
  `pointerdown` and `keydown` and calls `endHold` as E1 and E2 say, and
  never calls `preventDefault` or stops the event. The side column shows
  `LastTrickPanel` where `ActionPanel` is, during play.
- `web/src/table/tableModel.ts`: `TableModel` and its parts gain what the
  holds and the panel need. `tableModel` fills them for a table with no
  hold:
  - `toAct` becomes `SeatView | null` (null during a hold);
  - `held: "trick" | "round" | null`;
  - `pausing: boolean`;
  - `previousTrick: { number: number; plays: readonly TrickPlay[] } | null`,
    for a round being played, the last entry of `tricks`;
  - `completed`: the completed rounds, for the history, each with its
    number, hand size, dealer, trump, chooser, and per seat the bid, the
    tricks won, whether the bid was made, the round's points and the
    running total;
  - `SeatView` gains `wonTrick: boolean` and
    `result: { made: boolean; points: number } | null`;
  - `TrickPlay` gains `winning: boolean`.
- `web/src/table/withPending.ts`, `ActionPanel.tsx`, `GameStatus.tsx`,
  `Table.tsx`, `SeatPlate.tsx`, `Scoreboard.tsx` and their CSS modules: the
  null `toAct`, the status lines of T3 and R3, the marks of T1, T2, R1 and
  R2, the strip's button of T5 to T7 and R5, and the "History" button.
- `web/src/i18n/messages/*.json`: the new texts, in all five locales. The
  en-GB texts are those quoted in the acceptance criteria, plus "Close" for
  the dialog's button.
- `web/src/test/gameSnapshots.ts`: `playingGame` can be given real
  completed tricks (leader, four cards by seat, winner) in place of a
  count; `TableOptions` gains the completed rounds and the last trick; a
  builder for a finished game.
- `web/src/dev/galleryFixtures.ts`: fixtures for a trick hold, a round
  hold, the panel with a trick and without, and the history with no round,
  a few rounds and many. `web/src/dev/TableGallery.tsx` shows a hold by
  passing `PlayView` a `Hold` built from two fixtures' snapshots, and
  shows the history as `RoundSheet` alone, outside any dialog, in boxes
  320, 480 and 900 px wide. The dialog's shell is not in the gallery: a
  modal dialog is sized to the window, not to a frame.
- Existing tests in `web/src/game/gameRoom.test.tsx`,
  `web/src/game/moves.test.tsx`, `web/src/live/games.test.ts`,
  `web/src/table/tableModel.test.ts` and
  `web/src/table/withPending.test.ts` that the new fields or a hold now
  break.

The first look of the marks, to be judged by eye in the gallery when the
work is presented:

- the winning card: a ring in `--color-accent`, as the chosen card of the
  hand has;
- the winner's seat: the tint a seat has on its turn;
- a seat's result in a round hold: the "Won" pill tinted with
  `--color-success` for a bid made and `--color-danger` for one missed,
  with "✓" or "✗" hidden from screen readers beside the visually hidden
  "Made bid" or "Missed bid", and a further pill with the points.

Must not change: `web/src/live/liveGame.ts`, `liveStream.ts` and
`pendingMove.ts`; `web/src/table/layout.ts` and the sizes in `METRICS`;
the rule that the page holds no rule of the game.

### Documents

- `docs/game-room.md`: a section on the displayed moment (when a trick is
  held, what ends a hold, what each hold shows), the panel, the history,
  and the changed table of what the room shows.
- `docs/live-state.md`: the display object, beside the pending move.
- `docs/table-layout.md`: only if the panel's use of `placeTrick` needs a
  line; the layout function does not change.
- `docs/rewrite/decisions.md`, only where this unit contradicts it:
  - D-36: the paragraph "Spectators get the normal pause …" is rewritten
    to D4 and D5 above, with the reason;
  - D-35, "Any pause ends early on a click or tap anywhere": reworded to
    what D6 lists;
  - D-35, "Turn indicators, prompts and highlighted cards follow the
    displayed moment …" and "Playing through the pause still works …":
    reworded to D10 and D11.

  Nothing new is added to `decisions.md`: the final round's hold and the
  empty hand are described in `docs/game-room.md` alone.
- `docs/setup/frontend-stream.md`: step 6 moves to done; the checklist
  lines of V1 that no longer apply, with their reasons; what was learned.
- `docs/setup/handover-to-claude-code.md`: the front end's status line and
  the order of work.

## Open questions

1. If `showModal()` is not implemented by the test environment (jsdom, in
   `web/package.json`), stop and ask before choosing another way to build
   the dialog.

## Tasks

Server:

- [ ] Add the three fields to `RoundResult` in `game.proto` and run
      `scripts/generate`.
- [ ] Add `CompletedRound` and fill it in `gameView`; share the winning
      bidder's rule and the made-bid rule as "Affected" says.
- [ ] Map the fields in `internal/api/snapshot.go`.
- [ ] Repair the engine tests the new type breaks:
      `internal/engine/view_test.go` and
      `internal/engine/view_property_test.go` compare a view's `Completed`
      with the state's. Each compares the embedded `RoundResult` of every
      entry instead, and checks nothing less than before.
- [ ] Have the test engineer write the tests of S1 to S5.
- [ ] Update `docs/api.md`.

Front end:

- [ ] Extend `web/src/test/gameSnapshots.ts`.
- [ ] `web/src/live/display.ts`: the settings, `holdFor`, `createDisplay`.
- [ ] Wire the display through `games.ts`, `createApp.tsx`,
      `renderApp.tsx`, `useGame.ts` and `GameRoom.tsx`.
- [ ] Extend `TableModel`; write `heldModel`.
- [ ] `PlayView`: the hold's model, and the presses and keys that end it.
- [ ] The marks on the trick's cards and the seats, the status lines, the
      strip's button.
- [ ] `LastTrickPanel`.
- [ ] `RoundHistory` and the "History" button.
- [ ] The messages, in five locales.
- [ ] The gallery fixtures.
- [ ] Repair the existing tests the change breaks.
- [ ] Have the test engineer write the tests of H1 to H8, E1 to E3, T1 to
      T9, R1 to R8, L1 to L4 and G1 to G6, then plant faults as
      `docs/testing.md` says.

Finishing:

- [ ] Update the documents listed under "Affected".
- [ ] Run the checks of M2.
- [ ] Request the code reviewer with this plan's path and the branch.

## Notes
