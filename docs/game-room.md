# The game room

The page a game is played on, and what its table shows. The room is in
`web/src/game`, the table's components in `web/src/table`. Where everything
on the table goes is in `docs/table-layout.md`; how the game is kept current
is in `docs/live-state.md`.

## The room

- A game keeps one address for its whole life: `/games/$gameId`. An id
  that is not a whole number above 0 is a game that does not exist, and no
  stream is opened for it.
- `GameRoom` holds the game through `useDisplayed` while it is shown, and
  shows exactly one view for the displayed moment (below):

| The game | Shown |
|---|---|
| Not yet received | a loading line |
| A completed trick held, in any phase | the table (`PlayView`), holding it |
| Bidding, trump choice, play | the table (`PlayView`) |
| Pregame | the setup screen (`Setup`) |
| Finished | the Game Over page (`GameOver`) |
| Missing | a line saying so, with a link to the lobby |
| Deleted | the loading line, while the page goes to the lobby with a notice |
| In a phase the page does not know, or finished with no progress | a line asking for a reload, with a link to the lobby |

- The phase is the server's: the room has no address of its own for it.
- A game deleted while the room shows it sends the viewer to the lobby, with the
  notice "“Sam’s game” was deleted" unless their own leave or delete
  removed it (`docs/live-state.md`).

## A locked game

A viewer who may not open a locked game (`docs/api.md`, "Locked games") sees
`LockedGame` in place of the room: a line saying so, a field for the code and
"Enter". It does not name the game, of which the server has sent nothing.

- **The invite link carries the code** as `?code=` (`invite.ts`). The page
  gives it by itself, once, if the game turns out to be locked, and shows the
  loading line meanwhile. A code that fails is left in the field, with the
  failure under it.
- **The code leaves the address** once the game shows or the call has ended,
  replacing the entry in the browser's history. After a call that found the
  person signed out it stays, so that sign-in returns them with it.
- **The query is read raw,** with `URLSearchParams`: the router reads a value
  that is valid JSON as that value.
- **A person removed from a locked game** while it shows is sent here by
  their stream's `GAME_LOCKED`.

## The setup screen

`Setup` shows a game before its start, from the snapshot alone, and uses no
services: what it does goes through the callbacks it is given, so the
gallery can show it.

- **The hero:** "Setup" over the game's name, a line on what to do, and
  three stat cards: seats occupied, AI players, and seats ready (an AI
  player is always ready), each over the seats sent. Under them a status
  line says what the game waits for: more players, the named players who
  are not ready ("you" first), an AI player that is no longer available,
  the host to start, or, for the host, that it is ready to start.
- **The viewer's panel.** A seated viewer has "Ready up", with one button
  that follows the snapshot ("I’m ready" or "Mark not ready"); the host
  also has "Start game", enabled once every seat is filled, everyone is
  ready and no seat is listed in `unoffered_ai_seats`. A viewer with no seat has the snapshot's way in: "Take a seat",
  or "Take an AI player’s seat" with a line saying why, or a line that the
  game is full. Opening the address takes no seat.
- **The code** of a locked game shows to a seated viewer above the quick
  actions.
- **Quick actions:** "Copy invite link", which copies the game's address,
  with the code when the snapshot holds one, and says so in a notice. When
  copying fails the notice says to use the address bar or, since that never
  holds a code, gives the code to share. Beside it are "Rename game" for the host; "Leave"; and
  "Delete game" for the host and an admin. Here, at the table and on Game Over these are tiles
  (`ActionTile`): a small uppercase heading over the action's name, which
  alone names the button for a screen reader, and an icon in a square on
  the right. "Delete game"'s heading, "Can’t be undone", is its
  description. On hover the copy and rename tiles tint with the accent, the
  others with the danger colour; "Delete game" has its icon tinted red even
  at rest.
- **Renaming** opens a modal dialog, the focus in a field holding the
  game's name. "Save" is disabled while the trimmed text is the name in
  force, and while it has more than 40 characters, counted as the server
  counts them; a text over the limit is flagged on the field. The text is
  sent as typed, a blank one included, which the server names after the
  host. The rename is a room action: while it is in hand the buttons are
  disabled, "Save" reads "Saving…" and the dialog cannot be dismissed. The
  dialog closes when the action leaves hand, so after a success the title
  already shows the new name, and a failure's toast is not hidden behind
  it. Cancel, Escape and the backdrop close it; the focus returns to the
  tile.
- **Seating:** a row for each seat, in seat order, with its name as the
  table names it (its "You" and "AI" markers included), whether it is
  ready, an "Open seat" pill where nobody holds it, a "Host" pill for the
  host's, and the viewer's own seat tinted. Under an AI seat's name a muted line gives its personality's
  name and its version, as "Reckoner 1.0" (`AiLabel`), or "No longer
  available" for a seat in `unoffered_ai_seats`. A personality's name is the
  message `setup.ai.names.<label>` where the language has one, and the name
  the server sent where not (`useAiName`): only a name that is a word, such
  as Random's, is translated. A seat with no name to show has no line. The host has "Remove" on each other
  human's row.
- **AI seats:** for the host, a summary, "Add AI player", which adds the
  first entry of the pregame's `offered_ai` at its first difficulty, and a
  row for each AI seat with a menu of the entries of `offered_ai`, in order,
  and "Remove". The page names no player itself. With nothing offered,
  "Add AI player" is disabled. Choosing in the menu
  changes the seat's player at once. A seat in `unoffered_ai_seats` shows
  a disabled, selected "No longer available" until the host chooses
  another.
  Nobody else sees the controls, only a line that the host configures them.
  There is no choice of difficulty: every AI player is added and changed at
  the first difficulty it is offered at, its strongest.
- The hero's two parts, and the seat list and the AI panel, sit side by
  side where both fit and stack where not, by wrapping on each part's
  least width. The screen is at most `--page-width` (72 rem) wide,
  as the lobby is, and shares the look of its hero and stat cards with
  the lobby's (`web/src/styles/hero.module.css`).

## The Game Over page

`GameOver` (`web/src/game/GameOver.tsx`) uses no services,
as `Setup` does. It opens with a card holding a kicker ("Game complete")
over the game's name and a line under it. Every list of
seats on it is in the scores' order: the order of play from the
viewer's seat, or the one they left, else seat 1. Its buttons are
"Leave", which goes to the lobby at once and calls nothing, since nobody leaves a
game that is over, and "Delete game" for an admin alone: the server
refuses the host once the game is over.

- **The result:** the line gives the number of rounds completed. The
  winners are the snapshot's `winners`, in a chip; when all four or none
  are listed nobody is marked. Two tiles name the trump chosen in the most
  rounds and the player who chose the trump in the most, with the count,
  everyone level named; with no rounds neither shows. A card for each
  player gives the final score, bid accuracy (a percentage, a count and a
  bar), rounds won, total tricks and biggest round; a winner's card has an
  accent border and a ribbon. Beside or below, the scores with their
  "Score sheet" button, then the buttons.
- **The statistics** (`gameStats`) count what each completed round
  states: `made`, `tricks`, `scores`, `trump` and `trump_chooser`. Nothing
  is worked out backwards from totals. A round is won by every seat with
  the round's highest points, if above 0.
- The statistics and the aside sit side by side where both fit and stack
  where not, by wrapping on each part's least width. The page, the
  room's own lines and the table are at most `--page-width` (72 rem)
  wide.

## The room's actions

Every action on the table that is not a move is a room action
(`docs/live-state.md`): one at a time, not repeated, with an error toast
on failure and none on success.

- **While one is in hand** every button that starts one is disabled, the
  leave and delete buttons and a dialog's confirm included; a dialog's
  cancel, the copy button and a visitor's "Leave" are not. The button
  pressed shows that it is working ("Marking…", "Starting…", "Leaving…",
  "Deleting…") where it has words for it.
- **On the table,** the side column ends under the scores with "Copy invite link", as on the setup
  screen, for a seated viewer, then "Leave",
  "Take your seat back" when the snapshot allows it, and "Delete game" for
  the host (the snapshot's `host_user_id`) and an admin. `PlayView` draws
  what the room hands it there, and the gallery hands it nothing. When the
  latest snapshot is finished, as it is only under the last round's hold,
  "Leave" alone remains, and goes to the lobby. The Game Over
  page has its own buttons (above).
- **"Leave"** asks first for a seated viewer; for anyone else, someone who
  left their seat included, it goes to the lobby at once and calls nothing.
- **The dialogs** (`ConfirmDialog`, `web/src/dialog`, which the lobby
  shares) are modal, as the round history is,
  with the focus on their cancel button ("Stay", "Keep it"). The leave
  dialog says what leaving will do, from the latest snapshot: free the
  seat, or once the game has started hand it to an AI that can be taken
  back; or delete the game when the viewer is the last human playing
  (`leave_deletes_game`). Confirming calls the server and closes the dialog;
  on success the page goes to the lobby. Cancel, Escape and the backdrop close it
  and return the focus to the button that opened it.

## The displayed moment

When a trick completes, the page holds it on the table for a pause before
showing what came next. The pause is the page's alone and never holds up
the game: the server's state may run ahead of what a paused page shows.
The display object that decides it is in `docs/live-state.md`.

- **When a trick is held.** Only when the page was up to date and exactly
  one trick has completed since. A trick that did not end its round is a
  *trick hold*; the trick that ended a round, the game's last included, a
  *round hold*. The first snapshot a page receives is never held. A page
  further behind, as a spectator who looked away may be, goes straight to
  the latest: replaying each missed trick would be a nuisance.
- **How long.** The pause length of the person's settings (2 s unless
  changed; `docs/settings.md`). With the pause after each trick off there
  are no trick holds, with the pause at the end of each round off no round
  holds, and with a length of 0 neither. The settings in force when a hold
  would start decide it: a change applies from the next hold, and neither
  ends nor lengthens one already running.
- **What ends it.** Its timer; a pointer press anywhere; a key, except
  Tab, Shift, Control, Alt and Meta alone or any key with Control, Alt or
  Meta down, so moving the focus and browser shortcuts do not make the
  table jump; and the viewer's own move. A press or key still does what
  it was for. Snapshots that arrive during a hold change nothing on screen
  and do not move its end. When it ends the page shows the latest, with
  no further hold.
- **What a trick hold shows** (`heldModel`): the snapshot that completed
  the trick. The held trick is on the table, its winning card marked
  with a gold rim and glow and named so ("Queen of hearts, winning
  card"), the winner's seat tinted gold and marked "Won the trick". Gold
  (`--color-winner`) keeps the winner apart from the accent ring of a card
  being chosen. The side card says who won ("Won by Kim", "Won by you").
  No seat is marked to act. The tricks won, pills and facts are those of
  the held moment.
  - **Playing through.** When the latest has the viewer leading the next
    trick of the same round, their hand is live as on any turn, so they
    can play at once; nothing else prompts them.
  - **"Pausing…"** is the strip's button when the latest names the viewer
    to act and they cannot play through. It is the one text during a hold
    that reflects the latest and not the held moment: it explains why the
    hand is not live. Otherwise the button reads "Waiting for" the
    trick's winner.
- **What a round hold shows:** the round's last trick (`last_trick`), with
  its winner marked, and the round that ended as the completed round
  states it: its number, dealer, trump, bids against its hand size, each
  seat's bid and tricks won, and on each seat its tricks won of its bid
  and whether the bid was made ("3/3 ✓" or "1/3 ✗", tinted) and the
  round's points ("+13"). The
  side card's heading reads "Round 3 is over". The scores include the
  round. The viewer's hand is empty and keeps its place, with no strip button, and
  the bid and trump panel waits: the next round's cards appear with it
  when the hold ends, so a new hand of another size does not rearrange the
  table under the held trick. After the game's last round the hold shows
  over the finished game, and the room then shows the Game Over page.

## The play view

`PlayView` lays out:

- **The stage,** the whole of the room. It takes its size from the
  room, never from what is drawn in it: the room is the window below the
  header, and the play view is placed absolutely within it, so it adds
  nothing to the room's height. It scrolls when the table does not fit,
  and always keeps a place for its scrollbar on both sides, so one
  appearing changes no size and what it holds stays centred.
- In the stage, **the table's column,** at most `--page-width` wide and
  centred, so that its edges line up with the header's row. The table is
  laid out for the column's width and the stage's height, each measured
  with a `ResizeObserver` (`useElementSize`).
- In the table's column, **the table and the side column.** The column holds the
  panel of the round's choices while there is one to make (below), or the
  "Last trick" panel while cards are played, and under it a floating card.
  It opens with a kicker, "Game 12", and at the end of its line, while
  cards are played, a box with "Trick" over "3 / 7". Under them, at the
  card's full width, the phase as its heading ("Bidding", "Choosing
  trumps", "Trick play") over whose turn it is ("Turn: Kim", "Turn: You"),
  or during a held trick who won it, the player's name in the accent
  colour; during a held round the heading is "Round 3 is over" alone. The
  two are one status, announced to screen readers together. Then a bordered box of four facts two by two, each a small
  uppercase label over its value: the round, the dealer, the trump (or
  "Not chosen yet") and the bids made against the cards dealt. Then the
  scores.
  `placeTable` chooses: the column, `SIDE_COLUMN_WIDTH` wide, goes beside
  the table only when the table laid out in the narrower space fits, has
  cards at least `SIDE_COLUMN_SHARE` (0.9) of their size in the whole
  width, and keeps its arrangement: the column never turns the cross of
  seats into the stacked table. Otherwise it goes below the table, which
  then has the whole width and height, and the column, with the bid and trump
  forms, is below the hand. The column is `SIDE_COLUMN_WIDTH` (320 px) wide
  beside the table.

## What the table shows

`tableModel` reads a snapshot into what the table draws, and works out
nothing the snapshot does not say.

The viewer's pending move (`docs/live-state.md`) is then laid over it by
`withPending`: their bid on their seat, their trump named, or their card
out of the hand and in the trick. It shows the move alone. Whose turn is
next, who wins a trick and what phase follows are never worked out in the
page. A move is laid only over the version of the game it was made on.

- **Where each seat is.** The viewer's seat is at the bottom. Someone
  watching stands at seat 1, or at the seat they left while an AI plays it
  for them. The rest follow in the order of play.
- **Seats** show the player's name and markers, this round's bid once it is
  made, and tricks won once play has started. The seat whose turn it is is
  highlighted. The dealer has a short marker, with the full word as its
  title.
- **The hand** is shown only to someone playing a seat. During play, on the
  viewer's turn, the cards the server does not list as playable are
  dimmed; at every other time the hand is at full brightness.
- **The trick in play** is placed by `placeTrick`, its players taken from
  the leader round, with the jitter of its round and its number in the
  round.
- **The pills** in the trick area repeat two facts of the side card in
  short, where the layout puts them: the bids against the cards dealt
  ("4/5") and the trump's symbol, in red or black on the pill's surface
  colour, the black light in the dark scheme; "NT" (translated) for no
  trumps, and a dash before it is chosen. Each has the fact in full as its
  label and title.
- **The pictures**, in Oldtime alone, are a magician at the left of the
  trick and a fortune teller at the right, where the layout finds room for
  them (`docs/table-layout.md`): decoration, hidden from assistive
  technology, behind the trick's cards, at 60% opacity, taking no press.
  They are two empty elements whose image only Oldtime's rule gives, so no
  other theme downloads it. The "Last trick" panel has none. In Oldtime
  the table's frame holds a pentagram at 20% of the accent, behind
  everything on the table, in place of the page's, which would lie over the
  cards (`docs/web-app.md`, "Styles").
- **The scores** list each seat's total in the order of play from the
  bottom seat, keyed by seat. Under an AI seat's name the same line as on
  the setup screen gives its personality's name and version, also on Game Over;
  nothing else at the table shows the version. A stand-in's line adds whom
  it plays for: "Reckoner 2.0 · standing in for Kim". The seats with the most
  points are highlighted, unless every seat has as many. A "Score sheet" button opens the
  round history (below).

### The "Last trick" panel

`LastTrickPanel` heads the side column while a round is played, holds
included, and is not shown during bidding or the choice of trump. It shows
the round's completed trick before the one on the table: when up to date,
the most recent; during a trick hold, the one before the held trick;
during a round hold, the one before the round's last. Before there is one
it reads "No trick completed yet". The cards are placed by
`placeTrick("cross", …)` at 56 px, with the jitter of their round and
number, so the trick looks as it did on the table; each card's player is
named on its side, cut short where it does not fit, and the winning card
is marked and named as on the table.

### The round history

The "Score sheet" button opens `RoundHistory`, a native `<dialog>` opened with
`showModal()`, titled "Score sheet", with the focus on its close button.
It closes on that button, Escape or a press on the backdrop, and the focus
returns to "Score sheet". Escape and the backdrop are handled by the shared
shell `ModalDialog` (`web/src/dialog`), not left to the browser.

- It lists the completed rounds of the snapshot the table is drawn from:
  the latest when up to date, and during a hold the snapshot that started
  it, so a round hold includes the round just ended. Nothing is fetched.
- Each round has its number, hand size, dealer, and trump with the seat
  that chose it; each seat a cell with its bid, tricks won, "Made bid" or
  "Missed bid", the round's points and its running total, and a star on
  the chooser's. The seats are in the order of play from the bottom seat,
  and their names stay at the top while the rounds scroll. "No completed
  rounds yet" before the first.
- `RoundSheet`, everything inside the dialog, is the size container of its
  own layout. Where the facts and four seats fit side by side, a round is
  one row and a cell two lines of words; where not, the round's facts are
  a line above its cells, each three short lines of figures, with a key at
  the head. The words a screen reader hears are the same in both, from
  visually hidden text; both drawn forms are hidden from it.

### Names

`seatNames` gives every seat's name, and nothing else names a seat.

- A human is named by their display name. An AI player, a stand-in for
  someone who left included, by the name the server drew for its seat
  (`AiPlayer.display_name`, `docs/api.md`), the same in every language.
- A stand-in's name says whom it plays for in a tooltip ("Standing in for
  Kim") wherever `PlayerName` shows it, and the muted line under it says so
  too where there is one. A name written into a sentence carries neither.
- People who share a name are all numbered, in seat order: "Sam (1)" and
  "Sam (2)". Names that differ only in case, or in how an accent is
  encoded, count as shared, and each keeps its own spelling.
- An AI player whose name is taken is numbered from 2, after the people,
  and never causes a person to be numbered.
- The person a stand-in plays for is numbered from 2, last of all, if
  their name is taken.
- A number is skipped if it would make a name someone at the table has.
- `PlayerName` shows a name the same way everywhere: the viewer's with a
  "you" marker, an AI's with an "AI" marker.

### Keeping a hand's rows

`useTableLayout` lays the table out and keeps a hand's split into two rows,
as `docs/table-layout.md` requires:

- It splits the hand afresh, and lays the table out with those rows. If
  the layout uses two rows, the split is kept for the round.
- While a split is kept, the rows are the kept ones less the cards played.
- The split is dropped when the layout uses one row, at a new round, or if
  the hand holds a card the split does not.
- One row is ordered by `oneRow`. Within a suit, cards rise in rank from
  left to right.

## Making a move

Every control shows what the server allows: the bids it lists with its
reason for each it refuses, the trumps it lists, the cards it lists as
playable. The page holds no rule of the game. While a move is pending no
other can be made. A move the server accepts raises no toast: the move on
the table is the confirmation. One it refuses goes back, with a toast.

### The bid and trump panel

`ActionPanel`, at the head of the side column during bidding and the
choice of trump. Everyone sees its title, a badge saying whose turn it is
("Your turn", "Waiting for Kim"), and every seat's bid, listed from the
viewer round the table in the order of play, with the seat to act marked.
On the cross table each seat's position word (bottom, left, top, right) is
shown beside its name; on the stacked table the words are left out, since
a seat there is not where its word places it.

- **The bid** is a number typed into a field and submitted. A seated
  viewer who has not bid has the form.
  - It can be typed before their turn; it can be submitted only on it. The
    field takes the focus when their turn comes, which also brings it into
    view where the column is below the hand.
  - A bid that would be refused is left as typed and not sent, with the
    reason beneath the field: nothing typed, more than may be bid, the
    limit on bids of 0, or the dealer's sum. The range and the reasons are
    those of the options the server lists on the viewer's turn; before it
    no range is shown and nothing is flagged. The field and the reason
    pulse once, unless the system asks for less movement.
  - The form goes while the bid is pending and once it is made. A bid the
    server refuses comes back in the field as it was typed.
- **The trump** is chosen and then confirmed, by the winning bidder alone:
  a tile for each suit the server lists, in the order of the hand's suits
  (spades, hearts, clubs, diamonds), "No trumps" beneath if it is listed,
  and a "Confirm trumps" button that is disabled until one is chosen.
  Pressing the chosen one again puts it back. The first tile takes the focus
  when the choice comes, if nothing else has it.

### Playing a card

On the viewer's turn to play, each card the server lists as playable is a
button, named as the card is spoken; the rest stay pictures. The buttons
are in the order the hand is shown, so the keyboard's order is the
screen's.

- **The focus goes to the first playable card** when the viewer's turn
  comes, if nothing else has it, as after their last move took its control
  away. It is never taken from another control.
- **Choosing, then playing,** with card confirmation on, the default.
  A card under the pointer comes to the front and grows a little.
  Pressing a card chooses it: it lifts, with a ring. The strip's button then plays it. Pressing the chosen card again
  puts it back, as does pressing anywhere else on the page; from the
  keyboard, pressing it again plays it, so a card can be played without
  leaving the hand.
- **One press,** with card confirmation off: pressing a playable card, by
  pointer or from the keyboard, plays it at once, and no card is ever
  raised. A card chosen when confirmation goes off is put back. The hand
  follows a change of the setting at once.
- **The strip above the hand** (`HandStrip`) has three places:
  - in the middle, during play, the button: "Play card" on the viewer's
    turn, enabled once a card is chosen; "Playing…" while a card is
    pending; "Waiting for Kim" otherwise. With confirmation off, a line of
    status takes its place, announced politely: "Playing…", "Pausing…",
    "Tap a legal card to play immediately" on the viewer's turn, or
    "Waiting for Kim", by the first that holds; it is cut short with an
    ellipsis where it does not fit, as the button is;
  - at the right, "Any card", on the viewer's turn when every card of the
    hand is playable, so that a hand with nothing dimmed is known to be the
    server's answer;
  - at the left, the title, "Your hand".
- **What shows in the strip follows from its own width and the words,** at
  no set size: the button always, in the middle whether or not the others
  show; the title and the note each while it fits in half of what is left
  beside the button.
- **The hand's panel** frames the strip and the cards, bordered and tinted
  as the trick area is.
- A card chosen and not played is forgotten when it can no longer be
  played, and is not chosen when the turn next comes.
- The button's spoken name starts with the words it shows, and adds the
  card chosen.
- A card that is slow to send is greyed in the trick until the server
  answers, and a bid shown faint in the panel's list.

## The look

The colours are tokens in `tokens.css` (`docs/web-app.md`).

- **The room** (`PlayView`) is felt in the dark scheme: a gradient lit from
  two corners, a glow in the middle and a faint speckle. Each of these
  colours is `light-dark(transparent, …)`, so the light scheme shows the
  plain background.
- **The table's frame** is a rounded panel with a soft shadow: a gradient of
  the surface colours in the light scheme, felt in the dark. Its padding,
  `frameInset`, is 3% of the stage's width, between 8 and 24 pixels, and
  the table is laid out in the space inside the frame.
- **The trick area** is a translucent panel; **seats** are translucent
  panels, tinted with the accent when it is their turn. A seat's bid and
  tricks won are one pill, tricks won first: "Bid 3" before trick play,
  "Won 1/3" during it and "3/3 ✓" with a "+13" pill at a round's end. A
  seat narrower than `7rem` shows the figures without the word, and no
  points pill: the widest locale's words would be cut off. A screen reader
  hears the facts in words at every width.

### Cards

`PlayingCard` is an outer box, which the layout places, around a face. The
box is the size container its face measures, so everything on the face is
a share of the card's width and a card looks alike at any size.

- A white rim and a fainter inner frame, on a face shading from
  `--color-card-face` to `--color-card-face-end` in both schemes.
- The rank and suit in the top left corner and, upside down, in the bottom
  right, with the suit large in the middle. The rank is in
  `--color-card-ink`, the suits in their own colours.
- A deep shadow, so the cards float, and a shadow under each suit symbol,
  red-tinted for hearts and diamonds.
- A dimmed card is partly grey and darker.
- Ranks and the cards' spoken names come from the message files.

## The gallery

`/dev/table` shows the table in every situation of
`web/src/dev/galleryFixtures.ts`, in frames of several screen sizes, with
no server and no sign-in. Only a development build has it: `main.tsx`
loads it behind `import.meta.env.DEV`, which a production build replaces
with false. `scripts/check-prod-build`, run by `scripts/lint`, fails if
any module under `web/src/dev` is in a production build, and a lint rule
refuses a static import of one from the app.

- `?fixture=<id>&width=<px>&height=<px>` shows one frame alone at the top
  left, for a screenshot; `&locale=<locale>` chooses the language, and
  `&confirm=off` shows the hand that plays at one press.
- Every gallery takes `&theme=high_roller` or `&theme=oldtime`, and
  `&scheme=light` or `&scheme=dark`. Without them, or with any other value,
  it is in Standard and follows the device: `web/src/dev/galleryLook.ts`
  sets the root's `data-theme` and `data-scheme`, and clears what the
  head's script set from the browser's copy.
- A fixture with a hold passes `PlayView` a `Hold` built from two
  snapshots. The history's fixtures show `RoundSheet` alone, outside any
  dialog, at 320, 480 and 900 px: a modal dialog is sized to the window,
  not to a frame.
- The fixtures are built with `web/src/test/gameSnapshots.ts`, which the
  tests use too.
- `/dev/setup` shows the setup screen in the same way, at several widths:
  for the host, a seated player, a visitor at each way in, and a full
  table ready to start. `?fixture=<id>&width=<px>` shows one alone.
- `/dev/gameover` shows the Game Over page in the same way:
  one winner who is the viewer, two winners, all four level, 26 rounds
  seen by an admin spectator, and ties in both highlight tiles.

## Testing

- `web/src/test/gameSnapshots.ts` builds snapshots as the server sends
  them: `pregameGame`, `biddingGame`, `trumpGame`, `playingGame`
  and `finishedGame`, with
  cards written as `cards("QH 10S")`, `human` and `ai` occupants, and
  completed tricks and rounds (`trick`, `roundResult`).
- jsdom implements no `showModal()` or `close()`; the test setup adds a
  stand-in that sets and clears `open` and fires `close`. A test changes
  the pauses or card confirmation by the settings `GetMe` answers with
  (`someSettings`).
- The room's tests (`gameRoom.test.tsx`) run the whole app on the fake
  server, send snapshots on a driven stream, and read the page as a person
  would: by role and by the en-GB text of a message.
- The tests of moves (`moves.test.tsx`) do the same and act as a player
  does, then read what the server received. A press by a pointer is a
  click that counts itself (`detail: 1`); a key on a button is one that
  does not, as in a browser.
- The browser test (`web/e2e/`, run by `scripts/test e2e --browser`, see
  `docs/testing.md`) plays two rounds of a game on local staging: two
  people, each in a browser of their own, and two AI players. The host creates the game
  through the lobby's dialog, and the guest, in the lobby, takes a seat by
  the "Join" of the game's card. Before the game starts it
  reads from the backends' `stream opened` lines which backend holds each
  person's game stream, and moves one person's by leaving the game's page
  and coming back until the two differ, so every move reaches one of them
  through the other backend. It plays through the page's own controls,
  knowing no rule of the game, ends each pause with a key, and stops once
  both pages show round 3. It checks that both show the same scores, with
  no error toast, no "reconnecting" and no stream reopened on the way.
  The end of a game is left to the API's whole-game test and the pages'
  own tests.
