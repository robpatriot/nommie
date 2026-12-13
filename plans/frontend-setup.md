# Setup: the game room before the start, and the room's actions

The front end's seventh step is done as three units, each with its own
branch and pull request:

1. **Setup** (this plan): the setup screen, the actions a person takes on a
   game's table, and a way to create a game.
2. Game Over, with its statistics.
3. The complete game in a real browser on two backends, then the
   network-fault scenarios.

## Goal

A person can create a game, and everyone who opens its address before it
starts sees the setup screen in place of today's one line: who sits where,
who is ready, and the action that fits them (take a seat, mark ready, add
or remove an AI player, remove a player, start, leave, delete). Once the
game is in play the table offers leaving, taking a seat back and deleting.
After this unit a whole game can be set up and played by hand in a browser
with no console.

Read first: `docs/game-room.md`, `docs/web-app.md`, `docs/live-state.md`,
`docs/table-rules.md`, "The calls" in `docs/api.md`,
`proto/nommie/v1/game_service.proto` and the pregame messages of
`proto/nommie/v1/game.proto`. v2's setup screen is described in section
1.1 of `docs/rewrite/v2-reference/v2-behaviour-ui.md`; its source is
`../nommie-v2/apps/frontend/app/game/[gameId]/_components/game-room`
(`ReadyPanel.tsx`, `SetupSeatList.tsx`, `AiSeatManager.tsx`) and
`game-room-view.tsx` one folder up. Its look is the starting point; copy
none of its code.

## Acceptance criteria

Front-end criteria are shown by tests that run the whole app on the fake
server (`renderApp`, `createFakeServer`), act as a person does and read
what the server received. Text is found by its message key, given in
"Binding". "The viewer" is the signed-in person. "Seated" means playing a
seat of this game.

### Creating a game

1. The home page shows, under the welcome line, the heading
   `home.newGame.title` and under it a form with a text field labelled
   `home.newGame.name` and a button `home.newGame.create`.
2. Submitting it calls `CreateGame` once with the field's text as `name`,
   exactly as typed, empty included. On success the address becomes
   `/games/<game_id>` for the id answered.
3. While the call is out the button is disabled and reads
   `home.newGame.creating`; a second submit sends nothing.
4. If the call fails, an error toast shows the error, the address is
   unchanged, the field keeps its text and the button can be used again.

### The setup screen

5. A game in its pregame shows the setup screen, not the line
   `game.pregame`: a heading with the game's name, and above it the line
   `setup.kicker`.
6. Under the heading is the paragraph `setup.description`, and three
   stat cards, each a label, a figure and a line of description, counted
   from the snapshot alone:
   - `setup.stats.total.label` and `.description`: the occupied seats
     over the seats sent, as "3/4";
   - `setup.stats.ai.label` and `.description`: the number of seats an
     AI holds;
   - `setup.stats.ready.label` and `.description`: the occupied seats
     not in `not_ready_seats`, over the seats sent, as "2/4". An AI
     player is always ready, so it is counted.
   **The status line,** under the stat cards, says what the game waits
   for, from the snapshot alone:
   - `free_seats` not empty: `setup.status.players` with `n` the number of
     free seats;
   - otherwise `not_ready_seats` not empty: `setup.status.notReady`, with
     `viewer` = `only` when the viewer's is the one seat listed, `also`
     when theirs and others' are, `other` when theirs is not; `names` is
     the other listed seats' names, in seat order, joined as a list in the
     page's language;
   - otherwise, for the host: `setup.status.start`; for anyone else:
     `setup.status.host`, naming the host.
7. **The seat list,** titled `setup.seats.title`, has four rows in seat
   order, each headed `setup.seats.seat` with its number. The server
   always sends four seats; the list has a row for each seat sent. A row
   shows:
   - an occupied seat's name, as the table names seats (an AI player's
     placeholder name and "AI" marker, the viewer's "you" marker); a free
     seat reads `setup.seats.free`;
   - `setup.seats.ready` or `setup.seats.notReady` for an occupied seat:
     not ready exactly when the seat is in `not_ready_seats`. A free seat
     has neither;
   - `setup.seats.ai`, `setup.seats.human` or `setup.seats.open`;
   - `setup.seats.yours` on the viewer's own seat, and on no other;
   - `setup.seats.host` on the seat of the human whose user id is
     `host_user_id`, and on no other.
   **Names.** Every name on the setup screen and in its buttons' names,
   the status line's `names` and host included, is the seat's name as
   `seatNames` gives it for the four pregame seats, so a repeated name is
   numbered here as on the table.
8. A later snapshot changes the screen with no action by the viewer; a
   snapshot in bidding replaces the setup screen with the table.

### Taking a seat

9. A viewer with no seat sees, by the snapshot's `join`:
   - `JOIN_OPTION_FREE_SEAT`: a button `setup.join.free`, which calls
     `JoinGame`;
   - `JOIN_OPTION_AI_SEAT`: the line `setup.join.aiNote` and a button
     `setup.join.ai`, which calls `TakeAISeat`;
   - `JOIN_OPTION_FULL`: the line `setup.join.full` and no button;
   - any other value: neither.
   They see no ready button. Opening the address calls neither `JoinGame`
   nor `TakeAISeat`.

### Ready and start

10. A seated viewer sees the ready panel: `setup.ready.title`,
    `setup.ready.description` and one button, `setup.ready.mark` when
    their seat is in `not_ready_seats` and `setup.ready.unmark` when not.
    It calls `SetReady` with `ready` true and false respectively. The
    button follows the snapshot: nothing is kept locally.
11. The host (`viewer_is_host`) also sees a button `setup.start.button`.
    By the snapshot it is enabled exactly when `free_seats` and
    `not_ready_seats` are both empty; a pending action disables it as
    well (24). It calls `StartGame`. Nobody else sees it.

### The host's controls

12. The host sees the panel `setup.ai.title` with:
    - the summary `setup.ai.summary`, `ai` being the number of seats an AI
      holds and `filled` the number of occupied seats;
    - a button `setup.ai.add`, by the snapshot enabled exactly when
      `free_seats` is not empty (and disabled by a pending action, 24),
      which calls `AddAI` with personality
      `AI_PERSONALITY_RANDOM` and difficulty `AI_DIFFICULTY_STRONG`;
    - a row for each AI seat with its seat number, its name and a button
      named `setup.ai.remove` with the seat number, which calls `RemoveAI`
      with that seat; with no AI seat, the line `setup.ai.none`;
    - the footer `setup.ai.open` with `n` the number of free seats, which
      reads "All seats filled" at 0.
    The panel has no menu of personality or difficulty.
13. Anyone who is not the host sees, in that panel's place, the line
    `setup.ai.notHost` and none of its controls.
14. The host sees, on the row of each other human in the seat list, a
    button named `setup.seats.remove` with that player's name, which calls
    `RemovePlayer` with their user id. Their own row has none, AI rows
    have none here, and nobody else sees any.

### Leaving, deleting and the invite link

15. Under the heading `setup.actions.title` are the buttons of 15 to 17.
    Everyone sees a button `setup.actions.copy`. It writes the page's full
    address to the clipboard and shows the notice `notice.linkCopied`; if
    the clipboard refuses, the notice `notice.linkNotCopied`.
16. Everyone sees a button `room.leave.button`. For a viewer with no seat
    it calls nothing and goes to the home page. For a seated viewer it
    opens the leave dialog (20).
17. The host, and an admin who is not the host (`admin` on the signed-in
    user), see a button `room.delete.button`, which opens the delete
    dialog (21). Nobody else sees it.

### On the table

18. While the table is shown (bidding, trump choice, play, and holds), the
    side column ends, under the scores, with:
    - `room.leave.button` for everyone: the leave dialog for a seated
      viewer, straight to the home page for anyone else;
    - `room.seatBack.button` when the snapshot's `can_take_seat_back` is
      set, which calls `TakeSeatBack`;
    - `room.delete.button` for the viewer whose user id is the game's
      `host_user_id`, and for an admin.
    When the latest snapshot is finished or abandoned, which happens
    only while a hold is shown over it, the column ends with
    `room.leave.button` alone, and for everyone it calls nothing and goes
    to the home page: nobody may leave or return to such a game.
19. The play view shows none of these in the table gallery
    (`/dev/table`), which has no server.

### The dialogs

20. **The leave dialog** is modal, titled `room.leave.title`, with the
    focus on its `room.leave.cancel` button when it opens. Its body is:
    - before the start: `room.leave.pregame`, or `room.leave.pregameLast`
      when the snapshot's `leave_deletes_game` is set;
    - after the start: `room.leave.started`, or `room.leave.startedLast`
      when `leave_ends_game` is set.
    The body follows the latest snapshot while the dialog is open.
    `room.leave.confirm` calls `LeaveGame`; on success the dialog closes
    and the address becomes `/`. Cancel, Escape and a press on the
    backdrop close it and call nothing; the focus returns to the button
    that opened it.
21. **The delete dialog** is the same, titled `room.delete.title`, with
    the body `room.delete.body`, and buttons `room.delete.confirm` and
    `room.delete.cancel`. Confirming calls `DeleteGame`; on success the
    address becomes `/`.
22. If the call from a dialog fails, the dialog closes, an error toast
    shows the error and the address is unchanged.

### Every action of the room

These hold for `JoinGame`, `TakeAISeat`, `LeaveGame`, `TakeSeatBack`,
`SetReady`, `AddAI`, `RemoveAI`, `RemovePlayer`, `StartGame` and
`DeleteGame`.

23. Each call carries the game's id and the version of the latest snapshot
    the page holds, during a hold too.
24. One action at a time: from a press until its action has ended,
    further presses send nothing, and these buttons are disabled: every
    button that calls one of these directly (take a seat, ready, start,
    add and remove an AI, remove a player, take your seat back), the
    seated viewer's `room.leave.button` and `room.delete.button`, which
    open a dialog, and a dialog's confirm button. A dialog's cancel
    button, the copy button and the leave button of a viewer with no seat
    stay enabled. Three quick presses of the ready button send one
    `SetReady`.
25. An action that succeeded ends when the page holds a snapshot at or
    past the version the call answered, or the game is gone. Until then
    the button pressed stays disabled, so the old state is never offered
    again. A `LeaveGame` answered with `deleted` ends at once.
26. While its action is pending the button pressed reads: ready
    `setup.ready.marking` or `setup.ready.unmarking`, start
    `setup.start.starting`, leave's confirm `room.leave.leaving`, delete's
    confirm `room.delete.deleting`. The others keep their words.
27. A call that fails, for any reason, ends the action at once and shows
    an error toast with the error. It is not sent again. A failure with
    `UNAUTHENTICATED` shows no toast.
28. A call that succeeds shows no toast.

### A game deleted under the viewer

29. When the game stream says `deleted` while the room shows the game, the
    address becomes `/` and the notice `notice.gameDeleted` names the
    game, by the name of the last snapshot held.
30. The viewer whose own `DeleteGame` or `LeaveGame` removed the game sees
    no such notice, whichever of the call's answer and the stream's
    `deleted` arrives first.
31. An address whose game does not exist still shows the line
    `game.notFound`, with no notice.

### Notices

32. A notice appears in the toasts' corner with a dismiss button, is
    announced politely (`role="status"`, where an error toast is an
    alert), and goes by itself 5 seconds after it appeared, by the app's
    clock. An error toast still stays until dismissed.

### The server

33. A pregame snapshot's `leave_deletes_game` is true exactly when the
    viewer is seated and theirs is the only seat a human holds. It is
    false for a viewer with no seat. Shown by a test of the engine's view
    and by an API test that reads the snapshot for the last human, for one
    of two humans, and for a visitor.

### Checks

34. Every new message is in all five locales; `scripts/lint`, the type
    check and `scripts/test` pass.
35. A second `scripts/generate` changes nothing.

## Decisions

None of these needs a record in `docs/adr/`: each is cheap to reverse or
plain from the code.

- **The seventh step is three units.** As one it held two unrelated
  screens and a new test tier with a change to CI. Rejected: one unit (too
  large to review; trouble with the browser tests in CI would hold up both
  screens); two units with both screens together (two looks to agree in
  one diff).
- **A game is created from a small form on the home page.** The lobby is
  the eighth step, but Setup cannot be tried by hand, and the browser test
  cannot start as a person does, without a way to create a game. The form
  is the piece of the lobby the eighth step keeps. Rejected: no control
  until the lobby.
- **The page sends the name as typed and applies none of the server's
  rules for it** (trimming, 40 characters, the default name). A refusal
  arrives as an error toast. `maxLength` counts UTF-16 units, not
  characters, so it would enforce a different rule.
- **Setup follows v2's screen,** written afresh: the hero card with the
  ready panel, the quick actions, the "Seating" list with its pills, and
  the host's separate "AI seats" panel with the line non-hosts see in its
  place. Agreed departures:
  - no "Manual sync" action: the stream keeps the page current and the
    reconnecting indicator reports trouble;
  - the game's name is the title, with "Setup" above it; "Add players"
    and "Game {id}" go;
  - the description paragraph stays, with its last sentence corrected:
    v2's said the match begins when every seat is marked ready, and the
    host now starts it;
  - a status line is added under the stat cards, saying what the game
    waits for. The cards stay beside it: they give the figures, and the
    line says what has to happen before the game can start, which
    nothing else on the screen puts in words;
  - new, because the rules changed: "Take a seat" (opening a link no
    longer joins), "Start game" (nothing starts by itself), the host
    marker, removing a player, and deleting.
  Rejected: the AI controls folded into the seat rows, v2's panel
  stays; and dropping the three stat cards for the status line alone:
  they repeat the seat list but are liked and stay.
- **The AI panel adds and removes only.** The server offers one
  personality, and difficulty makes no difference to a random player, so
  menus would be controls that do nothing, and naming personalities is the
  AI track's work. `ChangeAI` is not called by the page yet. Rejected:
  both menus now; a difficulty menu alone.
- **The server says when leaving would delete an unstarted game.** A new
  field on the pregame snapshot, set by the engine's view as
  `leave_ends_game` is for a started game. Rejected: the page counting the
  humans, which is a rule of the table worked out in the page.
- **A spectator keeps v2's "Leave" button,** which calls nothing and goes
  home. Someone who left their seat is a spectator in this.
- **The room's actions are not optimistic and not retried.** They are
  deliberate and rare, their buttons stay on screen, and a "Leave" or
  "Delete" repeated by itself after a long outage would surprise. So: one
  action at a time, disabled buttons while it is out, the stream's
  snapshot as the confirmation, an error toast on any failure. Rejected:
  the moves' mechanism (laying the action over the state and repeating it
  by the back-off).
- **A version conflict is shown like any refusal.** The page sends the
  latest version it holds, so a conflict needs another person's change in
  the time a call takes. Rejected: repeating the action on the new
  version, since the person confirmed it against a state they could see
  ("leaving will free your seat" may have become "will delete the game").
- **An action stays pending until the stream catches up with its
  answer.** Otherwise the button is live again for a moment with the old
  state, and a second press is a certain version conflict.
- **A deleted game sends its viewers home with a notice,** in place of
  the line the room showed. Everyone in the game is to be told and
  returned. The notice is raised outside React, by the games registry, so
  it is raised once however often a component mounts. The line stays for a
  game that never existed.
- **Notices are a second kind of toast** in the same corner: a message
  key and its parameters, gone after 5 seconds or on dismissal. Three
  exist: link copied, link not copied, game deleted. An error toast is
  unchanged. Rejected: a toast that stays for a copied link.
- **The table's actions reach `PlayView` as a slot** it draws at the foot
  of the side column. The table's components keep knowing nothing of the
  services, and the gallery shows the table without them.
- **Who is host on the table** is the signed-in user's id compared with
  the snapshot's `host_user_id`; in the pregame the snapshot's
  `viewer_is_host`. Never a seat number.
- **Admin deletion is offered on the setup screen and the table only.**
  The finished and abandoned pages are the next unit's.

## Affected

### Binding

**The definitions.** `proto/nommie/v1/game.proto`, in `PregameState`:

```proto
  // Whether the viewer is seated and is the last human at the table, so
  // that their leaving would delete the game.
  bool leave_deletes_game = 7;
```

Generated code is regenerated with `scripts/generate`, never edited.

**The engine.** `PregameView` in `internal/engine/view.go` gains
`LeaveDeletesGame bool`, set in `ViewFor`; `internal/api/snapshot.go`
copies it. The engine decides it; no other package counts humans.

**What must not change:** the table's components under `web/src/table`
import nothing from `web/src/app` or `web/src/live/games`; the behaviour
of moves and holds; `game.notFound`, `game.finished`, `game.abandoned` and
`game.unknown` and the lines that show them.

**Messages.** These keys, with this en-GB text; the other four locales
carry the same keys. `game.pregame` and `game.deleted` are removed.

| Key | en-GB |
|---|---|
| `home.newGame.title` | New game |
| `home.newGame.name` | Game name (optional) |
| `home.newGame.create` | Create game |
| `home.newGame.creating` | Creating… |
| `setup.kicker` | Setup |
| `setup.description` | Confirm who is seated, add AI players where needed, and ready up once your table is set. The host starts the game when everyone is ready. |
| `setup.stats.total.label` | Total players |
| `setup.stats.total.description` | Human or AI seats assigned |
| `setup.stats.ai.label` | AI players |
| `setup.stats.ai.description` | AI players currently seated |
| `setup.stats.ready.label` | Ready players |
| `setup.stats.ready.description` | Marked ready so far |
| `setup.status.players` | `{n, plural, one {Waiting for # more player} other {Waiting for # more players}}` |
| `setup.status.notReady` | `{viewer, select, only {Waiting for you to be ready} also {Waiting for you and {names} to be ready} other {Waiting for {names} to be ready}}` |
| `setup.status.start` | Ready to start |
| `setup.status.host` | Waiting for {name} to start the game |
| `setup.ready.title` | Ready up |
| `setup.ready.description` | Mark yourself ready. The host starts the game once every seat is filled and everyone is ready. |
| `setup.ready.mark` | I’m ready |
| `setup.ready.unmark` | Mark not ready |
| `setup.ready.marking` | Marking… |
| `setup.ready.unmarking` | Unmarking… |
| `setup.start.button` | Start game |
| `setup.start.starting` | Starting… |
| `setup.join.free` | Take a seat |
| `setup.join.aiNote` | No seat is free. You can take the place of an AI player. |
| `setup.join.ai` | Take an AI player’s seat |
| `setup.join.full` | This game is full. |
| `setup.actions.title` | Quick actions |
| `setup.actions.copy` | Copy invite link |
| `setup.seats.title` | Seating |
| `setup.seats.seat` | Seat {n} |
| `setup.seats.free` | Waiting for player |
| `setup.seats.ready` | Ready |
| `setup.seats.notReady` | Not ready |
| `setup.seats.ai` | AI player |
| `setup.seats.human` | Human player |
| `setup.seats.open` | Open seat |
| `setup.seats.yours` | Your seat |
| `setup.seats.host` | Host |
| `setup.seats.remove` | Remove {name} |
| `setup.ai.title` | AI seats |
| `setup.ai.summary` | `{ai, plural, one {# AI player} other {# AI players}} · {filled}/4 seats filled` |
| `setup.ai.add` | Add AI player |
| `setup.ai.remove` | Remove AI from seat {n} |
| `setup.ai.none` | No AI players yet. |
| `setup.ai.open` | `{n, plural, =0 {All seats filled} one {# open seat waiting for a player} other {# open seats waiting for players}}` |
| `setup.ai.notHost` | The host is configuring AI players for this game. |
| `room.leave.button` | Leave |
| `room.leave.title` | Leave this game? |
| `room.leave.pregame` | Your seat will be free for someone else. |
| `room.leave.pregameLast` | You’re the last player here, so leaving will delete this game. |
| `room.leave.started` | An AI player will take over your seat. You can take it back while the game is in progress. |
| `room.leave.startedLast` | You’re the last player still playing, so leaving will end the game for good. |
| `room.leave.confirm` | Leave |
| `room.leave.leaving` | Leaving… |
| `room.leave.cancel` | Stay |
| `room.seatBack.button` | Take your seat back |
| `room.delete.button` | Delete game |
| `room.delete.title` | Delete this game? |
| `room.delete.body` | It will be removed for everyone, and can’t be brought back. |
| `room.delete.confirm` | Delete game |
| `room.delete.deleting` | Deleting… |
| `room.delete.cancel` | Keep it |
| `notice.linkCopied` | Invite link copied |
| `notice.linkNotCopied` | Couldn’t copy the link. Copy it from the address bar. |
| `notice.gameDeleted` | “{name}” was deleted. |

The seat list's remove button shows the short word `setup.seats.remove`
gives as its accessible name; what it shows on its face (the same words,
or an icon) is the implementer's choice.

**Test helpers** in `web/src/test/gameSnapshots.ts`, written by the
implementation session before the tests are requested:

```ts
/** A game not yet started, as the server sends it. */
export function pregameGame(options?: {
  /** The four seats; null is a free seat. Default: Sam (user 1), then three free. */
  readonly seats?: readonly (Occupant | null)[];
  /** The seats whose human has marked ready. Default: none. */
  readonly ready?: readonly Seat[];
  /** Default 1. */
  readonly hostUserId?: number;
  /** The seat the viewer plays; omitted, a visitor. */
  readonly viewer?: Seat;
  /**
   * Default: not offered for a seated viewer; else a free seat if one is
   * free, else an AI's seat if an AI is seated, else full.
   */
  readonly join?: JoinOption;
  /** Default false. */
  readonly leaveDeletesGame?: boolean;
  readonly version?: bigint;
}): GameSnapshot;
```

It sets `ready` on each seat listed in `ready`, and fills `free_seats`
with the null seats, `not_ready_seats` with the
human seats not in `ready`, and `viewer_is_host` when the viewer's seat
holds the human with `hostUserId`. The game is id 7, named "Sam’s game",
as the other builders' is.

`TableOptions` gains `hostUserId?: number` (default 0),
`canTakeSeatBack?: boolean` and `leaveEndsGame?: boolean` (default false),
which `progress()` writes into `GameProgress`.

### Suggested shape

**Room actions** (`web/src/live/roomActions.ts`), an object beside
`createMoves`, held in the registry's entry for the game and closed with
it:

```ts
export type RoomAction =
  | { readonly kind: "join" }
  | { readonly kind: "takeAiSeat" }
  | { readonly kind: "leave" }
  | { readonly kind: "takeSeatBack" }
  | { readonly kind: "setReady"; readonly ready: boolean }
  | { readonly kind: "addAi" }
  | { readonly kind: "removeAi"; readonly seat: Seat }
  | { readonly kind: "removePlayer"; readonly userId: bigint }
  | { readonly kind: "start" }
  | { readonly kind: "delete" };

export interface RoomActions {
  /** The action in hand, or null. */
  readonly get: () => RoomAction | null;
  readonly subscribe: (listener: () => void) => () => void;
  /**
   * Starts an action on the latest version held. Resolves true when the
   * call succeeded, false when it failed or was not started because
   * another is in hand or no game is held.
   */
  readonly run: (action: RoomAction) => Promise<boolean>;
  /** Whether the viewer's own leave or delete is in hand or has succeeded. */
  readonly removedByViewer: () => boolean;
  readonly close: () => void;
}
```

- `run` reads the version from `game.get()`, calls the API, and on
  success keeps the action in hand until a subscription to the game sees a
  version at or past the answer's, or a state that is not `ready`.
  `DeleteGame` answers no version, and a leave answered `deleted` has
  none: both end at once.
- On failure: `toApiError`, a toast unless `UNAUTHENTICATED`, then null.
- `Games` gains `actions(gameId)` and `run(gameId, action)`, and
  `useActions(gameId)` in `web/src/game/useGame.ts` mirrors `useMoves`.
- The registry subscribes to each game it opens: on the change to
  `deleted` it calls `toasts.showNotice` for `gameDeleted` unless
  `removedByViewer()`. The name comes from the last `ready` state, which
  the registry remembers, or `LiveGameState`'s `deleted` carries it.

**Toasts** (`web/src/toast/toasts.ts`): `Toast` becomes a union of the
error toast and `{ id, kind: "notice", notice }`, where a notice is
`{ key: "linkCopied" } | { key: "linkNotCopied" } | { key: "gameDeleted";
name: string }`. `createToasts(clock)` takes the app's clock for the
5-second removal (`NOTICE_MS` in `web/src/live/timings.ts`); `createApp`
already has the clock. `ToastRegion` draws a notice with `role="status"`.

**The room** (`web/src/game`):

- `GameRoom.tsx`: the `pregame` case shows `Setup`; the `deleted` state
  navigates home in an effect (`useNavigate`) and shows the loading line
  meanwhile. It passes the table's actions to `PlayView` as
  `actions={<TableActions … />}`.
- `Setup.tsx`: takes the snapshot, the user, the action in hand and a
  `run` callback, and uses no services, so the gallery can show it.
  Children, each small: the hero (kicker, name, description, stat cards, status line, and either
  the ready panel with the host's start button or the join panel), the
  quick actions, `SetupSeats`, `AiSeats`.
- `TableActions.tsx`: the buttons of criterion 18.
- `ConfirmDialog.tsx`: title, body, confirm and cancel labels, `busy`,
  `onConfirm`, `onCancel`. It is a native `<dialog>` handled as
  `RoundHistory` handles its own. Moving that handling (showModal, Escape,
  backdrop, focus back) into one shared shell that both use is the tidier
  form; `RoundHistory`'s behaviour and tests must not change.
- Seat names come from `seatNames` with `useNameWords`, given the pregame
  seats' occupants. `PlayerName` takes a `SeatView`; give it what it needs
  (name and whether the viewer) without building a table model.
- The list of names in the status line: `useFormatter().list` of
  `use-intl`.
- The clipboard: as `web/src/errors/ErrorDetails.tsx` copies a trace id.

**The look.** Tokens only (`web/src/styles/tokens.css`), CSS Modules, and
nothing that changes at a set window width. The hero's two parts and the
seat list beside the AI panel sit side by side where both fit and stack
where not, by flex wrapping on each part's least width, not by a media
query. The page scrolls as a column of at most the page width, as
`page.module.css` lays one out. Rows, pills and the tinted own row follow
v2's.

**The gallery** (`web/src/dev`): a page of its own, `/dev/setup`, loaded
as `main.tsx` loads `/dev/table`, since that gallery draws a `PlayView`
for every fixture. It shows fixtures of `Setup` for the host, a
seated player, a visitor at each join option, and a full table ready to
start, so the look can be judged at several widths.

**The home page** (`web/src/pages/HomePage.tsx`): the form, with
`api.game.createGame` and `useNavigate`.

**The server:** in `ViewFor`'s `Pregame` case, inside the branch where
the viewer has a seat: `v.LeaveDeletesGame = isHuman &&
humansPlaying(s.Seats) == 1`.

**Tests** the test engineer writes, by suggestion: `web/src/game/
setup.test.tsx`, `web/src/game/roomActions.test.tsx`,
`web/src/game/tableActions.test.tsx`, `web/src/pages/homePage.test.tsx`,
`web/src/toast/notices.test.tsx`; in Go, a spec test in
`internal/engine` and an integration test in `internal/api`. The existing
tests that read `game.pregame` and `game.deleted`, in
`web/src/game/gameRoom.test.tsx` and `web/src/game/holds.test.tsx`
("starts from a game in pregame", "ends a hold when the game is
deleted"), are named to it to change: a pregame now shows the setup
screen, and a deleted game sends the viewer home with the notice. Where
such a test renders the app on a pregame built as `value: {}`, it builds
it with `pregameGame` instead. `web/src/live/display.test.ts` renders
nothing and stays as it is.

**v2's tests.** Lines of `docs/rewrite/v2-reference/v2-test-scenarios.md`
on setup and leaving (section K, "Lobby / init", "AI seat management
(host, pre-game)", "Ready state", and the leave lines of "Frontend hooks")
and how this unit answers them, to be recorded in
`docs/setup/frontend-stream.md` as the earlier steps recorded theirs:

| v2's line | Here |
|---|---|
| Ready sends one request with the version; rapid clicks send one; a failure is an error toast; a snapshot in bidding switches the view | Tested (10, 23, 24, 27, 8) |
| Non-host guidance text; host's panel summary, add and remove; no panel after the start | Tested (12, 13, 8) |
| Leave: the request, then the lobby; a failed leave stays, with a toast | Tested (20, 22) |
| A spectator has no ready control | Tested (9) |
| The room renders at once from an initial state | No longer applies: no state is rendered by a server; the loading line shows until the first snapshot |
| Manual refresh works during a pending action | No longer applies: there is no manual refresh |
| The AI registry is fetched for the host only; the profile menu | No longer applies: no registry call exists, and the menus wait for the AI track |
| The local "marked ready" flag and its resets | No longer applies: nothing is kept locally; the button follows the snapshot |
| Mark-ready does nothing outside the pregame | No longer applies: no control exists then |
| A success toast on leaving; the stream closed before the leave request | No longer applies: success raises no toast, and the stream is the registry's |
| The join-failure overlay | No longer applies: opening a link joins nothing |

## Open questions

None.

## Tasks

- [ ] Add `leave_deletes_game` to the definitions, run `scripts/generate`,
      set it in the engine's view and copy it in the snapshot.
- [ ] Add `pregameGame` and the three `TableOptions` fields to
      `web/src/test/gameSnapshots.ts`.
- [ ] Add the messages to all five locales; remove `game.pregame` and
      `game.deleted`.
- [ ] Notices: the toast kind, its removal by the clock, its drawing.
- [ ] Room actions: the object, its place in the registry, `useActions`,
      the deleted-game notice.
- [ ] `ConfirmDialog`.
- [ ] `Setup` and its parts; the `pregame` case of `GameRoom`.
- [ ] `TableActions`, the slot in `PlayView`, going home on `deleted`.
- [ ] The home page's form.
- [ ] Setup fixtures in the gallery; look at them at narrow and wide
      sizes in a browser, in the light and dark schemes.
- [ ] Request the tests from the test engineer, from the acceptance
      criteria; check its diff; plant faults.
- [ ] Documents: `docs/game-room.md` (the room's table of views, setup,
      the actions, the dialogs), `docs/web-app.md` (the home page,
      notices), `docs/live-state.md` (room actions), and `docs/api.md` or
      `docs/live-updates.md` wherever the pregame snapshot's fields are
      described.
- [ ] `docs/rewrite/decisions.md`: under "Pregame: taking a seat",
      "Pregame: the host, and how games end early" and "Leaving, rejoining
      and watching", delete the lines this unit builds, which the
      documents above now state; keep what is not built (the lobby's
      lists, admin deletion from a finished game's page, the deferred
      items).
- [ ] `docs/setup/frontend-stream.md`: the seventh step as three units
      with the first done, the table of v2's tests above, what the next
      unit needs to know (admin deletion on the finished and abandoned
      pages; `ChangeAI` and the AI menus wait for the AI track), and
      anything learned the hard way. `docs/setup/handover-to-claude-code.md`:
      the front end's status line and the order of work.
- [ ] `scripts/generate` twice, `scripts/test`, `scripts/test backend
      --integration`, `scripts/lint`, `scripts/vuln`; then the code
      review.

## Notes
