# The table's layout

Where the seats, the trick and the hand go, and how big the cards are. The
code is `web/src/table`: `layout.ts` lays the table out, `handRows.ts`
chooses the rows of a hand, and `trickJitter.ts` keeps a trick's cards from
lining up.

## The shape of it

- **The layout is calculated, never measured.** `layoutTable` is given the
  width and height the table has and the number of cards in the hand. The
  same input always gives the same layout. Nothing on screen is measured and
  fed back in.
- **Every size is a multiple of the card's width,** except the strip above
  the hand. The card's height, the gaps, the seats, the trick area and the
  hand's panel are all fixed multiples of it, held in `METRICS`, so the
  table zooms as one picture. The card's width is in pixels, between
  `cardWidthMin` and `cardWidthMax`.
- **The strip above the hand follows its text.** It holds a button and a
  note whose size follows the font, not the cards, so its height and the
  space above it are pixels, held in `SPACING`: `stripHeight` and
  `stripAbove`. They are the CSS's sizes at the default font size; the
  button and the note stretch to the strip's height. The space below it
  is the room a chosen card rises into, `handChosenRise`, and follows the
  card.
- **There are no breakpoints.** The table has a few arrangements, and each
  needs so many card widths across, and so many card widths and pixels
  down. The arrangement used is the one
  that allows the largest cards.
- **The functions know no cards and no rules of play.** They work from how
  many cards there are, and of which suits.

## Positions

A seat's position is where its viewer sees it: `bottom` is the viewer, and
play passes clockwise to `left`, `top` and `right`.

## The arrangements

Three things are chosen together.

| Choice                  | Options                                                                                                                                                                                                                                                     |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The table and its trick | `cross`: a seat on each side of the trick area, and each card of the trick towards the seat that played it. `stacked`: the four seats in two rows of two above the trick area, and the trick's cards side by side in the order played, each named (the row) |
| The pills               | `corners`: the trick area's two pills in its top corners, beside the cards. `strip`: in a strip of their own above the cards                                                                                                                                |
| The hand                | One row, or two                                                                                                                                                                                                                                             |

The trick follows the table. Around the cross of seats, each card lies
towards the seat that played it, and the seat names the player. Under
stacked seats no card lies towards its seat, so the row names each card
instead. The types keep the two apart (`table` and `trick`), but only these
two pairs are laid out.

- The hand may have two rows only when it is given as two (`bottom` above
  0). Someone watching has no hand (`hand: null`) and no place is kept for
  one. An empty hand keeps the place of one row, so the table does not move
  when the last card is played.
- The stacked table is the narrower, and is also the shorter, because the
  row of a trick is shorter than the cross.
- The pills in the corners take no height, but need the trick area wide
  enough for them beside the cards that come as high as they do: the top
  card of the cross, or the whole row. The strip costs height and no width.

### What each needs

In card widths, with the names of `METRICS`, and in pixels, with those of
`SPACING`:

- **Hand width:** `2 × handPadding + 1 + (n − 1) × handStepMin`, where `n`
  is the number of cards in its longest row, taken as 1 for an empty hand;
  0 for someone watching.
- **A seat** is `seatWidth` wide and `seatHeight` high.
- **The pills** are `trickPillWidth` by `trickPillHeight`, `trickPillInset`
  from the trick area's top and its side. Their size is fixed so that
  whether they clear the cards is known without measuring their text; the
  widest they hold is a count of bids such as 13/13.
- **Trick area:** the trick's box and `trickPadding` on every side; with the
  pills in a strip, the box starts `2 × trickPillInset + trickPillHeight`
  below the area's top instead. The box
  of the cross is `1 + 2 × trickCrossX + 2 × trickJitter` wide and
  `cardHeight + 2 × trickCrossY + 2 × trickJitter` high. The box of the row
  is at least `1 + 3 × trickRowStepMin` wide, and
  `max(trickRowRaise) + cardHeight + trickLabelGap + trickLabelHeight` high.
  Given more width it grows, to `1 + 3 × trickRowStepMax` at most, so that
  the cards and their labels spread out: `trickBoxSize` takes the width
  there is as its third argument, and without one gives the widest box.
- **Width of the trick area with the pills in the corners:** also at least
  the width of the cards beside the pills, with a pill, `trickPillInset`
  and `trickPillClear` on each side. Those cards are the top card of the
  cross moved its furthest either way (`1 + 2 × trickJitter`), and the row
  at its tightest. The cards of the cross beside the top one start below
  the pills.
- **Width of the cross table:** two seats, two gaps and the trick area; or
  the hand, if wider.
- **Width of the stacked table:** the widest of two seats and a gap, the
  trick area, and the hand.
- **Height of either:** two seats, two gaps and the trick area; then, with a
  hand, a gap and the hand's panel. The panel holds `stripAbove`, the
  strip (`stripHeight`), `handChosenRise`, the hand and `handPadding`
  below it. `handChosenRise` is room for a chosen card, which rises with
  a ring, to stay clear of the strip. The hand is
  `cardHeight` high, and `handRowOffset` more with two rows. So a table
  with a hand needs `gap + cardHeight + handChosenRise + handPadding` card
  widths down, plus `handRowOffset` with two rows, and
  `stripAbove + stripHeight` pixels, more than the table
  alone. Someone watching needs no pixels down.

### How one is chosen

1. For each combination, the largest card is the largest width, no greater
   than `cardWidthMax`, at which what it needs fits the space both ways:
   the least of `space width ÷ card widths across`,
   `(space height − pixels down) ÷ card widths down` and `cardWidthMax`.
2. A combination whose largest card is narrower than `cardWidthMin` does not
   fit.
3. Of those that fit, the one with the largest card is used, except that
   the cross table is used whenever its largest card is at least
   `CROSS_PREFERENCE` (0.9) of that. The cross is the taller, so without
   this it would lose wherever height is short, and appear only where both
   tables reach `cardWidthMax`. Between equal sizes the order of preference
   is: the cross table before the stacked; then the pills in the corners
   before the strip; then one row of the hand before two.
4. If none fits, `fits` is false and the cards are `cardWidthMin` wide. Of
   the combinations narrow enough for the space, the one needing the least
   height at that card width is used, so that the page scrolls down and never sideways, of the
   cross table's if any is narrow enough; if none is narrow enough, the one
   needing the least width. Ties go by the same order of preference.

What follows:

- The seats are round the outside wherever the width allows, and stacked
  only where it does not.
- More space never makes the cards smaller, and fewer cards never do,
  except where the cross table takes over from the stacked: there the cards
  may become smaller, to no less than `CROSS_PREFERENCE` of their size.
- Nothing is placed outside the table's `size`. When the table fits, its
  `size` is no larger than the space. A table too wide for the space is
  laid out at the width it needs, in the same way.

## What comes back

All places are in pixels from the top left corner of the space.

- `seats`: a rectangle for each position. No two overlap, and none overlaps
  the trick area or the hand.
  - Cross: `top` above the trick area and `bottom` below it, each centred on
    it; `left` and `right` beside it, centred on its height. Each is
    `seatWidth` by `seatHeight`. The trick area takes the width between the
    side seats, up to that of the widest row of a trick and its padding, and
    the whole is centred across the table's `size`.
  - Stacked: two rows of two, in the order of play from the viewer:
    `bottom` then `left` in the first row, `top` then `right` in the second.
    Each seat is `seatHeight` high. The two of a row share the width
    that the gap between them leaves, half each, up to `seatWidthMax`; the
    pair is centred.
- `trickArea`, and inside it `trickBox`, where the cards go. The box is
  centred across the area, `trickPadding` below its top or below the strip,
  and is the box `trickBoxSize` gives for the area's width less the padding
  on both sides, or, with the pills in the corners, less a pill and the
  space either side of it on both sides, so that the row grows only as far
  as the pills let it. In the stacked table the area is the table's full
  width.
- `pills`: where they go (`place`), and a rectangle for each: `bids` at the
  trick area's top left and `trump` at its top right. No pill lies over a
  card of the trick or its label, wherever its cards may go.
- `pictures`: a `left` and a `right` rectangle, each `pictureWidth` by
  `pictureHeight`, or null. Only the cross table has them, and only where
  the space between the trick area's side and the trick's box is at least
  `pictureWidth` and `pictureClear` on either side. Each is centred across
  that space and down the space between the pills' lower edge and the area's
  lower edge, so it overlaps neither the box nor a pill. The layout knows
  nothing of themes: it always says where they would go, and the styles
  draw them in Oldtime alone (`docs/game-room.md`).
- `hand`: its panel, a gap below everything else, the table's full width
  and as high as what it holds, with `handPadding` at its sides and
  bottom; its strip, `stripAbove` below the panel's top, `stripHeight`
  high and `handPadding` inside its sides, which holds the control that
  plays a card (`docs/game-room.md`); its area, `handChosenRise`
  below the strip and as wide; and a place for each card.
  The strip's place is kept through every phase, so the table does not
  move when play begins. Someone watching has neither. With
  two rows the places are the top row's from left to right, then the bottom
  row's. With one row, every card of the hand is in it.

### The cards of the hand

- Each row is centred in the hand's area. Its cards are the same distance
  apart: as far apart as the area's width allows, no less than `handStepMin`
  and no more than `handStepMax`. A row that fits loosely is not spread to
  fill the width.
- At one card size and number of rows, the distance in pixels never grows
  as the space narrows.
- Each card lies over the one to its left, and every card of the bottom row
  over every card of the top row: `z` rises along the top row and carries on
  along the bottom.
- The top row is at the top of the hand's area, and the bottom row starts
  `handRowOffset` below that.

## A trick's cards

`placeTrick` places the cards played so far inside a box of the size
`trickBoxSize` gives, from the box's top left corner. It is given the
position of whoever played each card, in the order played.

- **The cards are stacked in the order played.** The first card is at the
  bottom and each later card lies over it (`z` is its place in the order),
  so the last card played is the one in full view. This is how a player
  reads the order of play.
- **The cross.** Each card starts centred in the box and is moved towards
  its seat: `trickCrossY` up for `top` or down for `bottom`, `trickCrossX`
  left for `left` or right for `right`. Cards facing each other overlap, so
  the stack shows. Without offsets to apply (see Jitter), the cards stay
  exactly there.
- **The row.** The cards run from left to right in the order played, evenly
  spaced so that four of them fill the box's width, the second and fourth
  raised by `trickRowRaise`. The distance between cards is below one card's
  width (`trickRowStepMin` to `trickRowStepMax`), so the cards always
  overlap and read as a pile, however wide the box. Each has a label for
  the player's name, centred under the card and as wide as the distance
  between cards, so labels never overlap; a name too long for it is cut
  short. All four labels are on one line, `trickLabelGap` below the cards
  that are not raised, so that no label lies over a card.
- Neither function depends on a table's layout: a trick can be placed at
  any card size, wherever a box of that size is drawn.

### Jitter

Cards placed exactly would line their edges up, and it would be hard to tell
which was which. Each card of the cross is therefore moved a little:
sideways for `top` and `bottom`, up or down for `left` and `right`.

- `trickJitter(round, trick)` gives the four offsets, as fractions of the
  card's width. Each is a whole number of steps, from 1 to `JITTER_LEVELS`,
  of `trickJitter / JITTER_LEVELS`, in either direction, and never 0.
- The same round and trick always give the same offsets. A trick's cards do
  not move as more are played, and the trick looks the same wherever it is
  shown.
- `top` and `bottom` never get the same offset, nor `left` and `right`.
- Tricks differ: over the tricks of a round the offsets are not all alike.
- **The box of the cross has room for every card moved its furthest,** so
  its size never depends on the trick shown, and no card leaves it.
- The row has no jitter. Its raised cards do the same job.

## The rows of a hand

`handRows.ts` works from the number of cards held in each suit. The suits
have a fixed order that settles ties: spades, hearts, clubs, diamonds.
Hearts and diamonds are red. A suit's cards are numbered from 0 in ascending
rank, and a row is a list of segments: so many cards of a suit, from a given
number.

### One row

`oneRow` orders the suits held so that as few neighbours as possible share a
colour. Between orders equally good, the suits come in their fixed order.
Suits not held are left out.

| Suits held            | Order                           |
| --------------------- | ------------------------------- |
| All four              | spades, hearts, clubs, diamonds |
| No hearts             | spades, diamonds, clubs         |
| No clubs              | hearts, spades, diamonds        |
| Spades and clubs only | spades, clubs                   |

### Two rows

`splitHand` chooses the rows of a hand too wide for one.

1. A hand of fewer than two cards has one row.
2. **Suits are kept whole if they can be:** if any way of sharing the suits
   between two rows, with at least one suit in each, leaves them differing
   by two cards or fewer, the best of
   those ways is used.
3. **Otherwise the largest suit is cut in two;** of suits equally large, the
   first in the fixed order. Its lowest cards go to one row and the rest to
   the other, each with any of the other suits, so that the rows differ by
   one card at most. That is always possible. A hand of one suit is cut in
   half this way.
4. The best way is the one with the fewest neighbours of the same colour,
   counted over both rows with each row in its best order; then the one
   with the most even rows; then the one whose top row starts with the
   earliest suit; then whose bottom row does; then the one with the lowest
   cards of a cut suit in the top row.
5. The longer row is the top one. Of two equally long, the top is the one
   that starts with the earlier suit.
6. Each row is ordered as a single row is.

Every card is in exactly one row, and at most one suit is in both.

### Keeping a split

The functions keep nothing. A caller that wants cards to stay in their rows
as a hand is played keeps the split itself:

- Call `splitHand` once, when the hand first needs two rows, and keep the
  rows.
- As cards are played, take each from its row and give `layoutTable` the
  rows as they now stand. Either row may be the shorter, or empty.
- When `layoutTable` answers with one row, drop the split and show the hand
  in the order of `oneRow`.

A hand kept this way goes from two rows to one and not back, unless the
space shrinks, and its cards never get smaller as it is played.
