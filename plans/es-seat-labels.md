# Seat facts that fit their seat

## Goal

A seat's facts line (its bid, tricks won and, at a round's end, its result
and points) is cut off at the seat's edges on small tables. It is worst in
es-ES, but it happens in every locale: in de-DE, es-ES and it-IT while
playing on a 320 px wide stacked table; in every locale but en-GB on the
short cross-table seats of a landscape phone; and in every locale, en-GB
included, once a round's result adds the points pill.

The seat's size is a fixed number of card widths, but the line is text
whose width depends on the language and the round's state, and nothing
makes it fit. Shrinking the text cannot fix it alone: the es-ES round-end
line needs about 214 px where the smallest seat, 94 px wide, has 90 inside
its 2 px border. Every width in this plan that a line "needs" includes the
line's own padding, and is compared with that inside width. This unit
changes what the line says so that it fits every seat in every locale:
bid and tricks won become one pill, the word drops on narrow seats and at
a round's end, and the points pill is hidden from view on narrow seats.

## Acceptance criteria

Figures below use en-GB words; every locale behaves the same with its own.
"Narrow" is a seat less than `7rem` wide; "wide" is one at least that.

1. A seat with no bid yet has no facts pill.
2. A seat that has bid, before trick play starts (`bid` set, `won` null),
   has one pill: on a wide seat the word "Bid" and the figure, "Bid 3"; on
   a narrow seat the figure alone, "3".
3. A seat during trick play (`bid` and `won` set, no `result`) has one
   pill showing tricks won, then the bid: on a wide seat "Won 1/3", on a
   narrow seat "1/3". There is no separate bid pill.
4. A seat at a round's end (`result` set) has a pill "won/bid" and the
   mark, "3/3 ✓" or "1/3 ✗", with no word at any width, tinted as today by
   whether the bid was made; and a points pill, "+13". On a narrow seat
   the points pill is not shown (`display: none`). A screen reader hears
   the points at every width from the words of criterion 5, not from the
   pill.
5. At every width a screen reader reads the seat's facts in words, with no
   bare figures: before play "Bid 3"; during play "Bid 3, Won 1"; at a
   round's end "Bid 3, Won 3, Made bid, +13" (or "Missed bid"). Every
   visible pill, the points pill included, is hidden from a screen
   reader, so nothing is read twice. These are
   the existing `table.bid`, `table.won`, `table.madeBid`,
   `table.missedBid` and `table.points` messages.
6. The round history's narrow cell shows tricks won, then the bid, "1/3
   ✗", as the seat does; its key (`table.history.key`) reads
   exactly: en-GB "Won / bid, points, total"; de-DE "Stiche / Ansage,
   Punkte, Gesamt"; es-ES "Bazas / apuesta, puntos, total"; fr-FR
   "Plis / contrat, points, total"; it-IT "Prese / puntata, punti,
   totale". Its wide
   cell and the words a screen reader hears from it do not change.
7. **Fit check, named:** in the table gallery (`/dev/table`, development
   builds only, see "Tasks"), for the fixtures `bidding-dealer`,
   `playing-your-turn` and `round-hold`, at the frames 320×520, 360×640,
   390×700 and 700×340, in each of the five locales, no seat's facts line
   is wider than the inside of its seat. The name line is outside this
   unit: a long name already shortens with "…", and it was measured to
   fit at 320×520 and 700×340 in en-GB, es-ES and fr-FR for
   `bidding-dealer`, `long-names` and `ai-names`. If the check finds a
   name line that does not fit, report it and do not fix it here.
8. Nothing else on the seat changes: the name line, its markers, the
   dealer marker, the turn and trick-winner tints, and the hidden "Won the
   trick" text.

## Decisions

- **One pill for bid and tricks won, read as tricks won of the bid
  ("Won 1/3").** Two worded pills cannot fit: the widest locale's pair
  needs about 100 px against 90 at the smallest seat, before any result.
  Won-of-bid reads as progress towards the bid during play; bid-of-won
  would show "3/0" at a round's start, which reads as "3 of 0". Rejected:
  shorter translations ("Ap. 2"), which fix only the playing state of
  es-ES; larger seats in `METRICS`, which would need seats more than twice
  as wide for the round-end line and push the cross table off small
  screens; text that scales with the seat (`cqi` units), which would need
  about 5 px text on the smallest seat.
- **The word drops below one width, `7rem`.** The widest worded pill is
  de-DE "Stiche 10/13", which needs about 100 px, so a seat needs about
  104 px for it, with its border; `7rem` (112 px at the default font size)
  leaves a margin. The threshold is in `rem` so that it grows with the
  text when the root font size is larger. The narrowest seat is 94 px
  wide, 90 inside (the cross seat at the smallest card, 1.8 × 52 px).
- **No word at a round's end, at any width.** The worded round-end line
  needs about 155 px, which only stacked seats on mid-size screens reach;
  even the widest cross seat is 158 px. The word was on the pill all round
  and the tint and mark carry the result, so one form everywhere is
  simpler and looks the same on every screen. Rejected: a second
  threshold that keeps the word where it fits.
- **On a narrow seat the points pill is not shown.**
  The worst round-end line, "13/13 ✓" and "+23" (13 tricks and the
  10-point bonus), needs about 105 px against the smallest seat's 90. The
  pill's tint and mark still say made or missed, the scoreboard's totals
  include the round, and a screen reader still hears the points from the seat's words. The same
  `7rem` threshold serves, since 105 px plus the seat's border is under
  112. Rejected: joining the points into the same pill (about 95 px, still
  over) and smaller text on the shortest seats (about 10 px on a phone).
- **The round history's narrow cell follows the seat: won/bid.** The same
  round must not read "1/3" on the seat and "3/1" in the history. The key
  above the cells changes with it in every locale.
- **No ADR.** The choice is cheap to change and confined to two
  components; `docs/game-room.md` describes the behaviour.

## Affected

### Binding

- `web/src/table/SeatPlate.tsx` and `SeatPlate.module.css`: the facts line
  as the acceptance criteria say. Its visible pills are hidden from a
  screen reader and words stand in for them (criterion 5).
- `web/src/table/RoundHistory.tsx`: the narrow cell's pair order only.
- `web/src/i18n/messages/*.json` (all five): the history key's new order,
  and the word each seat pill shows (new keys, below). The existing
  `table.bid`, `table.won` and `table.points` messages keep their text:
  the round history and the seat's screen reader text use them.
- `web/src/table/layout.ts` and `METRICS` do not change.
- `docs/game-room.md`: "What a round hold shows" (around line 191: the
  "Won" pill tinted, "+13") and the seats' look (around line 449: "the bid
  and tricks won as pills") describe the new pill.
- `docs/open-work.md`: the point under "Front end points to raise" that
  es-ES seat pills are cut off is deleted.

### Suggested shape

- Two new messages under `table`, holding only the word, so that the
  figures stay a separate element CSS can show alone:
  `seatBid`: "Bid", "Ansage", "Apuesta", "Contrat", "Puntata";
  `seatWon`: "Won", "Stiche", "Bazas", "Plis", "Prese"
  (en-GB, de-DE, es-ES, fr-FR, it-IT). Every locale puts the word before
  the figures, so the component composes `word figures`.
- In `SeatPlate`, one pill:
  - before play: `<span className={styles.word}>{t("seatBid")}</span> {bid}`;
  - during play: `<span className={styles.word}>{t("seatWon")}</span> {won}/{bid}`;
  - at a round's end: `{won}/{bid} <span className={styles.mark}>✓</span>`,
    with `data-made` on the pill as today, and the points pill with a
    class that the narrow query hides from view.
  - The pills are `aria-hidden="true"`, and one `styles.hidden` span
    (the existing visually-hidden class) holds the words of criterion 5,
    joined with ", " as `RoundHistory`'s `Cell` joins them.
- In `SeatPlate.module.css`, beside the existing `@container (width <
  12rem)` rule:

  ```css
  @container (width < 7rem) {
    .word { display: none; }
    .points { display: none; }
  }
  ```

  The space after the word is inside `.word` or removed with it, so a
  narrow "1/3" has no leading space.
- `RoundHistory.tsx` line 195: `{cell.won}/{cell.bid}`.

## Open questions

None.

## Tasks

- [ ] Add `table.seatBid` and `table.seatWon` to the five message files,
      and change `table.history.key` to the won/bid order in each.
- [ ] Rework the facts line in `SeatPlate.tsx` and `SeatPlate.module.css`.
- [ ] Flip the narrow cell's order in `RoundHistory.tsx`.
- [ ] Tests from criteria 1–6 and 8 (the `test-engineer` subagent, as
      `docs/testing.md` says). jsdom applies no container queries, so a
      test sees both the word and the points pill; that they hide on a
      narrow seat is the fit check's.
- [ ] Fit check (criterion 7): run the dev server from `web/`
      (`npx vite --port <free port>`). With Chromium from
      `@playwright/test` (already in `web/package.json`), in a throwaway
      script kept outside the repository, open
      `/dev/table?fixture=<id>&width=<w>&height=<h>&locale=<locale>` at a
      viewport of that size. CSS-module class names are hashed in the dev
      server, so select by substring: for each seat
      `li[class*="seat"]`, compare its `span[class*="facts"]`
      `scrollWidth` with the seat's `clientWidth`. Also look at a screenshot of `round-hold` at 700×340
      and 390×700 in es-ES.
- [ ] Update `docs/game-room.md` and delete the point from
      `docs/open-work.md`.

## Notes
