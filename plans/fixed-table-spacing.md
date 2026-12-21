# The strip above the hand follows its text

## Goal

The strip above the hand holds text-sized controls: the "Play card"
button, the "Any card" note and the "Your hand" title. Their size follows
the font, not the cards. Today the strip's height, and the space above and
below it, are multiples of the card's width. So the space around the
button is about 8 px at the smallest cards (52 px) and about 23 px at the
largest (88 px). It looks tight at one end and loose at the other.

The strip and the space directly above and below it become fixed numbers of
pixels, in step with the text. Everything else on the table keeps following
the card's width. The card's width follows the space, so the table zooms as
one picture: the seats, the trick area, the pills, the gaps between them,
and the hand panel's padding at its sides and bottom. The layout is still
calculated in `web/src/table/layout.ts` and never measured.

## Acceptance criteria

"c" is the layout's `cardWidth`. Pixel values are those of `SPACING` (see
Decisions). Every criterion holds over the sweep the layout tests already
use: widths and heights from 150 to 1600 px in steps of 50, and every hand
in `hands()` in `web/src/table/layout.test.ts`.

1. `layout.ts` exports `SPACING`, the strip's pixel values: `stripHeight`,
   `stripAbove` and `stripBelow`. `METRICS` no longer has
   `handStripHeight`. Every other value of `METRICS` is unchanged.
2. **The hand's panel, top to bottom:** the panel is `METRICS.gap × c`
   below the table. The strip starts `stripAbove` px below the panel's top
   edge and is exactly `stripHeight` px high at every card size. The cards'
   area starts `stripBelow` px below the strip. The panel ends
   `handPadding × c` below the area. The strip and the area are
   `handPadding × c` inside the panel's left and right edges.
3. **What a table with a hand needs, down:** the table's height as today,
   plus `(gap + cardHeight + handPadding) × c`, plus `handRowOffset × c`
   with two rows, plus `stripAbove + stripHeight + stripBelow` px. Someone
   watching has no hand, so their table needs no pixels down. Nothing the
   table needs across changes.
4. **Choosing the card size.** A combination's largest card is the least of
   `space width ÷ card widths across`,
   `(space height − pixels down) ÷ card widths down` and `cardWidthMax`.
   The rest of the choice is unchanged: `cardWidthMin`,
   `CROSS_PREFERENCE` and the order of preference. The test works out the
   expected choice independently from the needs in criterion 3 and compares
   it with `layoutTable` over the sweep.
5. **When nothing fits,** the cards are `cardWidthMin` wide. Heights are
   compared in pixels at that width:
   `card widths down × cardWidthMin + pixels down`. The rest of the rule is
   unchanged.
6. Every existing property of the layout still holds: the same input gives
   the same layout; more space, or fewer cards, never makes the cards
   smaller except where `CROSS_PREFERENCE` allows; nothing lies outside
   `size`; seats don't overlap. The existing tests not named in Tasks hold
   unchanged.
7. **The strip's button and note fit it.** The button (`.play`) and the
   note (`.note`) are as high as the strip, within 1 px, at the smallest
   and the largest cards. So neither is clipped, and the button's top is
   `stripAbove` px below the top of the panel's rectangle in the layout
   (the outside of its border). Checked in the table gallery by reading
   the bounding boxes of the strip, the button and the note in a browser
   (DevTools or a Playwright script kept outside the repository), at
   `/dev/table?fixture=playing-any-card&width=700&height=340`, where the
   table does not fit and the cards are `cardWidthMin`, and at
   `width=1920&height=1000`, where they are `cardWidthMax`. Confirm each
   size by the rendered width of a card. Also looked at by eye there, in
   the light and dark schemes: a chosen card of the top row, which rises,
   stays inside the panel.

## Decisions

- **Text-sized things follow the text; everything else follows the card.**
  Only the strip and the space directly above and below it become pixels.
  The gap between the table and the hand panel, and the panel's padding at
  its sides and bottom, stay multiples of the card, with the rest of the
  table.
  - Rejected: fixing all the table's spacings in pixels. The table would
    stop opening out as the window grows, and its proportions would change
    with the card size.
  - Rejected: spacings that follow the window directly. They match the card
    across the normal range, and part from it only once the cards stop
    growing. Beyond that point the table's parts would drift apart.
  - Rejected: sizing each area's cards independently. The hand's cards and
    the trick's would differ in size, which departs from v2's look.
- **One card size, worked out in code.** What a combination needs down is
  card widths plus pixels, so the card is `(space height − pixels) ÷ card
  widths` down. It is still the smaller of that and the width's answer,
  and no more than `cardWidthMax`.
- **The values,** in px:

  | Name | Today at 52 / 88 px cards | New |
  |---|---|---|
  | `stripHeight` | 29.1 / 49.3 | 29 |
  | `stripAbove` | 7.8 / 13.2 (`handPadding`), plus the strip's spare height | 12 |
  | `stripBelow` | 7.8 / 13.2 (`gap`) | 12 |

  - `stripHeight` is the button's height at the default font size:
    `--font-size-small` (14 px) at the body's line height of 1.5, plus
    `--space-1` (4 px) above and below. The note is the same height.
  - `stripAbove` and `stripBelow` are `--space-3` (0.75 rem) at the default
    font size. They sit between today's extremes, and above the smallest,
    which looked tight.
  - A chosen card rises by about 0.2 card widths, about 18 px at the
    largest cards. That is well within the `stripBelow + stripHeight +
    stripAbove` (53 px) above the cards.
- **The pixel values assume the default root font size of 16 px.** The
  layout works in pixels and reads no font setting, as today. With a larger
  browser font, the button's text still fits its 29 px box up to a root
  size of about 20 px, because of the next decision.
  - Rejected for now: reading the root font size and passing it to the
    layout. It is a new input, and the layout would have to follow a change
    of the setting. Recorded in the track file as a point to raise.
- **The strip sets the height of its button and note, not the other way
  round.** The button and the note stretch to the strip's height, with no
  padding above and below and their text centred in it. The strip's pixel
  height is then the one source of truth, and no CSS has to be kept in step
  with a number in TypeScript. At the default font size they look as they
  do now.
  - Rejected: a test that reads the CSS and the tokens as text and works
    out the button's height. It is brittle to parse, and it guards only the
    button, not the note.
  - Rejected: measuring the button. The layout is never measured.
- No ADR: the table's layout is specified in `docs/table-layout.md`, which
  this unit updates.

## Affected

### Binding

- `web/src/table/layout.ts`: exports `SPACING` with exactly the three names
  above, in pixels, and `METRICS` loses `handStripHeight`. Every other
  export keeps its name and signature: `layoutTable`, `trickBoxSize`,
  `placeTrick`, `CROSS_PREFERENCE`, `METRICS`'s other values, the types.
  `trickBoxSize` and `placeTrick` don't change. The `METRICS` doc comment
  says that every size is a multiple of the card's width except the strip's,
  in `SPACING`.
- `web/src/table/Table.module.css`: `.play` and `.note` take the strip's
  full height, with their text centred and no vertical padding. Their
  horizontal padding, font, colours and the rest of their look don't
  change. `.status` is unchanged. `.strip` keeps `align-items: stretch` and
  its 8 px (`--space-2`) padding at its ends. `.stripNote`'s layout may
  change as far as the note's stretching needs, provided the note is still
  hidden, and not clipped, where it does not fit in its half beside the
  button.
- `docs/table-layout.md`:
  - "The shape of it": every size is a multiple of the card's width except
    the strip and the space above and below it, which are pixels in
    `SPACING` because they hold text. "There are no breakpoints": each
    arrangement needs so many card widths across, and so many card widths
    and pixels down.
  - "What each needs": the height with a hand, as in criterion 3.
  - "How one is chosen": how the card size follows from card widths plus
    pixels.
  - "What comes back": the hand's panel, as in criterion 2.
- `docs/setup/frontend-stream.md`:
  - the "To judge by eye" item about the hand's panel gives the strip's new
    values. Its last sentence, about "Any card" fitting beside the button,
    stays;
  - "Every size is in `METRICS`" names `METRICS` and `SPACING`;
  - the short, wide window's item gives the cross table's height at the
    smallest cards worked out anew (371 px today), with
    `layoutTable` at 700 × 340.
- `web/src/table/layout.test.ts` keeps its sweep and its properties.

### Suggested shape

- In `layout.ts`, next to `METRICS`:

  ```ts
  /**
   * The strip above the hand, in pixels. It holds text, whose size follows
   * the font and not the cards. The values are those of the CSS at the
   * default font size: the button's height, and --space-3 above and below.
   */
  export const SPACING = {
    stripHeight: 29,
    stripAbove: 12,
    stripBelow: 12,
  } as const;
  ```

- `handHeight(combination)` returns `{ cards, px }`. `needs()` returns its
  height as `{ cards, px }`. The width stays a number of card widths.
  `choose()` uses `(space.height − px) ÷ cards` for the height. The fallback
  compares `cards × cardWidthMin + px`. `layoutTable` reads only `required.width`,
  which is unchanged.
- In `layoutTable`, the strip becomes
  `y: top + SPACING.stripAbove`, `height: SPACING.stripHeight`, and the
  area `y: strip.y + strip.height + SPACING.stripBelow`.
- CSS for the strip's contents:

  ```css
  .play { align-self: stretch; padding: 0 var(--space-4); }
  .note { display: inline-flex; align-items: center; height: 100%;
          padding: 0 var(--space-3); }
  ```

  `.note` sits inside `.stripNote`, a wrapping flex box with a `::before`
  of `height: 100%`. Check that the note fills the strip's height there
  without breaking the wrap that hides it when it does not fit.

## Open questions

None.

## Tasks

- [ ] Add `SPACING` and remove `handStripHeight` from `METRICS`.
- [ ] Rework `handHeight`, `needs` and `choose` to card widths plus
      pixels down, and use `SPACING` in `layoutTable`'s hand.
- [ ] Make the strip's button and note take the strip's height.
- [ ] Hand the acceptance criteria to `test-engineer`. Name the existing
      tests in `web/src/table/layout.test.ts` it may change: the needs
      model (`needs`, `expectedChoice`), and the tests whose titles start
      "a wide, short space gets the cross table", "the stacked table is
      used when only it is narrow enough", "size has room for what the chosen combination needs", "a stacked
      table too narrow for the row and the pills beside it", "someone
      watching has no hand" and "the hand's panel is a gap below everything else". Criterion 2 is
      checked over the whole sweep, by reworking that last test.
- [ ] Check `git status`: the test engineer changed only `layout.test.ts`.
      Plant faults (the strip's height scaled by `c` again; `stripBelow`
      left out of the needs) and confirm the tests catch them.
- [ ] Look at the table gallery (criterion 7).
- [ ] Update `docs/table-layout.md` and `docs/setup/frontend-stream.md`.
- [ ] `scripts/test web`, `scripts/generate` twice, `scripts/vuln`, then
      `code-reviewer`.

## Notes
