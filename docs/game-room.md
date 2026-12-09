# The game room

The page a game is played on, and what its table shows. The room is in
`web/src/game`, the table's components in `web/src/table`. Where everything
on the table goes is in `docs/table-layout.md`; how the game is kept current
is in `docs/live-state.md`.

## The room

- A game keeps one address for its whole life: `/games/$gameId`. An id
  that is not a whole number above 0 is a game that does not exist, and no
  stream is opened for it.
- `GameRoom` holds the game through `useGame` while it is shown, and shows
  exactly one view for the game's phase:

| The game | Shown |
|---|---|
| Not yet received | a loading line |
| Bidding, trump choice, play | the table (`PlayView`) |
| Pregame, finished, abandoned | a line saying so, with a link home |
| Missing or deleted | a line saying so, with a link home |
| In a phase the page does not know | a line asking for a reload, with a link home |

- The phase is the server's: the room has no address of its own for it.

## The play view

`PlayView` lays out:

- **The stage,** the whole of the room. It takes its size from the
  room, never from what is drawn in it: the room is the window below the
  header, and the play view is placed absolutely within it, so it adds
  nothing to the room's height. The stage is measured with a
  `ResizeObserver` (`useElementSize`). It scrolls when the table does not
  fit, and always keeps a place for its scrollbar, so one appearing changes
  no size.
- In the stage, **the table and the side column.** The column holds one
  floating card: whose turn it is, in the same words in every phase
  ("Waiting for Kim to bid", "Your turn to play"), announced to screen
  readers; then the round, the dealer, the trump (or that it is not chosen
  yet) and the bids made against the cards dealt, in full; then the scores.
  `placeTable` chooses: the column, `SIDE_COLUMN_WIDTH` wide, goes beside
  the table only when the table laid out in the narrower space fits, has
  cards at least `SIDE_COLUMN_SHARE` (0.9) of their size in the whole
  width, and keeps its arrangement: the column never turns the cross of
  seats into the stacked table. Otherwise it goes below the table, which
  then has the stage's full size. The column holds nothing that must stay
  in view.

## What the table shows

`tableModel` reads a snapshot into what the table draws, and works out
nothing the snapshot does not say.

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
- **The scores** list each seat's total in the order of play from the
  bottom seat, keyed by seat. The seats with the most points are
  highlighted, unless every seat has as many.

### Names

`seatNames` gives every seat's name, and nothing else names a seat.

- A human is named by their display name. An AI player has its seat's
  placeholder name from the message files: Ada, Bruno, Clara or Dario, for
  seats 1 to 4. An AI playing for someone who left is "AI for" them.
- A name already at the table is numbered: "Sam (2)". Humans are counted
  first, then AI players, each in seat order, so a person's own name is
  never the one numbered. Names kept as they are come first, and a number
  is skipped if it would make a name someone at the table has.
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
  panels with the bid and tricks won as pills, tinted with the accent when
  it is their turn.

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
  left, for a screenshot; `&locale=<locale>` chooses the language.
- The fixtures are built with `web/src/test/gameSnapshots.ts`, which the
  tests use too.

## Testing

- `web/src/test/gameSnapshots.ts` builds snapshots as the server sends
  them: `biddingGame`, `trumpGame` and `playingGame`, with cards written
  as `cards("QH 10S")`, and `human` and `ai` occupants.
- The room's tests (`gameRoom.test.tsx`) run the whole app on the fake
  server, send snapshots on a driven stream, and read the page as a person
  would: by role and by the en-GB text of a message.
