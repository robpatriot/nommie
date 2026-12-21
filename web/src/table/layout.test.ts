import { describe, expect, test } from "vitest";
import {
  CROSS_PREFERENCE,
  METRICS,
  POSITIONS,
  SPACING,
  layoutTable,
  placeTrick,
  trickBoxSize,
  type CardPlace,
  type HandRowCounts,
  type PillPlace,
  type Position,
  type Rect,
  type TableArrangement,
  type TableLayout,
  type TrickArrangement,
} from "./layout";
import { trickJitter } from "./trickJitter";

const M = METRICS;
const TOL = 1e-6;
/** Sizes closer than this are the same size when choosing. */
const SAME = 1e-9;
const MAX_RAISE = Math.max(...M.trickRowRaise);

const near = (a: number, b: number): boolean => Math.abs(a - b) <= TOL;

function at<T>(items: readonly T[], i: number): T {
  const item = items[i];
  if (item === undefined) throw new Error(`nothing at ${String(i)}`);
  return item;
}

function range(from: number, to: number, by: number): number[] {
  const result: number[] = [];
  for (let v = from; v <= to; v += by) result.push(v);
  return result;
}

const right = (r: Rect): number => r.x + r.width;
const bottomOf = (r: Rect): number => r.y + r.height;

function overlap(a: Rect, b: Rect): boolean {
  return (
    a.x < right(b) - TOL &&
    b.x < right(a) - TOL &&
    a.y < bottomOf(b) - TOL &&
    b.y < bottomOf(a) - TOL
  );
}

function within(inner: Rect, outer: Rect): boolean {
  return (
    inner.x >= outer.x - TOL &&
    inner.y >= outer.y - TOL &&
    right(inner) <= right(outer) + TOL &&
    bottomOf(inner) <= bottomOf(outer) + TOL
  );
}

// ---------------------------------------------------------------------------
// What each combination needs, in card widths, worked out from the
// specification.

interface Combo {
  table: TableArrangement;
  trick: TrickArrangement;
  pills: PillPlace;
  rows: 0 | 1 | 2;
}

/** A pill and the space either side of it, in card widths. */
const PILL_SPAN = M.trickPillInset + M.trickPillWidth + M.trickPillClear;
/** How far the box starts below the area's top with the pills in a strip. */
const STRIP_TOP = 2 * M.trickPillInset + M.trickPillHeight;

function trickAreaNeeds(combo: Pick<Combo, "trick" | "pills">): {
  width: number;
  height: number;
} {
  const top = combo.pills === "corners" ? M.trickPadding : STRIP_TOP;
  if (combo.trick === "cross") {
    const fits = 1 + 2 * M.trickCrossX + 2 * M.trickJitter + 2 * M.trickPadding;
    // Beside the pills only the top card reaches as high as they do.
    const beside = 1 + 2 * M.trickJitter + 2 * PILL_SPAN;
    return {
      width: combo.pills === "corners" ? Math.max(fits, beside) : fits,
      height:
        top +
        M.cardHeight +
        2 * M.trickCrossY +
        2 * M.trickJitter +
        M.trickPadding,
    };
  }
  const row = 1 + 3 * M.trickRowStepMin;
  return {
    width:
      combo.pills === "corners"
        ? Math.max(row + 2 * M.trickPadding, row + 2 * PILL_SPAN)
        : row + 2 * M.trickPadding,
    height:
      top +
      MAX_RAISE +
      M.cardHeight +
      M.trickLabelGap +
      M.trickLabelHeight +
      M.trickPadding,
  };
}

function longest(combo: Combo, hand: HandRowCounts): number {
  return combo.rows === 2
    ? Math.max(hand.top, hand.bottom)
    : hand.top + hand.bottom;
}

/** The space above the strip, and the strip, in pixels. */
const STRIP_PX = SPACING.stripAbove + SPACING.stripHeight;

/** A height of so many card widths and so many pixels. */
interface Down {
  cards: number;
  px: number;
}

/** The pixels a height takes at a card width. */
const pixelsAt = (down: Down, c: number): number => down.cards * c + down.px;

function needs(
  combo: Combo,
  hand: HandRowCounts | null,
): { width: number; height: Down } {
  const area = trickAreaNeeds(combo);
  let handWidth = 0;
  if (hand) {
    const n = longest(combo, hand);
    handWidth = 2 * M.handPadding + (n === 0 ? 1 : 1 + (n - 1) * M.handStepMin);
  }
  const tableWidth =
    combo.table === "cross"
      ? 2 * M.seatWidth + 2 * M.gap + area.width
      : Math.max(2 * M.seatWidth + M.gap, area.width);
  const handCards = hand
    ? M.gap +
      M.cardHeight +
      M.handChosenRise +
      M.handPadding +
      (combo.rows === 2 ? M.handRowOffset : 0)
    : 0;
  return {
    width: Math.max(tableWidth, handWidth),
    height: {
      cards: 2 * M.seatHeight + 2 * M.gap + area.height + handCards,
      px: hand ? STRIP_PX : 0,
    },
  };
}

/** In the order of preference between equal sizes. */
function combos(hand: HandRowCounts | null): Combo[] {
  const rows: (0 | 1 | 2)[] = !hand ? [0] : hand.bottom > 0 ? [1, 2] : [1];
  const result: Combo[] = [];
  for (const [table, trick] of [
    ["cross", "cross"],
    ["stacked", "row"],
  ] as const) {
    for (const pills of ["corners", "strip"] as const) {
      for (const r of rows) result.push({ table, trick, pills, rows: r });
    }
  }
  return result;
}

interface Choice {
  combo: Combo;
  cardWidth: number;
  fits: boolean;
}

function expectedChoice(
  width: number,
  height: number,
  hand: HandRowCounts | null,
): Choice {
  const all = combos(hand).map((combo) => ({
    combo,
    need: needs(combo, hand),
  }));
  const fitting = all
    .map(({ combo, need }) => ({
      combo,
      cardWidth: Math.min(
        width / need.width,
        (height - need.height.px) / need.height.cards,
        M.cardWidthMax,
      ),
    }))
    .filter(({ cardWidth }) => cardWidth >= M.cardWidthMin);
  if (fitting.length > 0) {
    const largest = Math.max(...fitting.map((each) => each.cardWidth));
    const cross = fitting.filter(
      ({ combo, cardWidth }) =>
        combo.table === "cross" &&
        cardWidth >= CROSS_PREFERENCE * largest - SAME,
    );
    let best: Choice | undefined;
    for (const { combo, cardWidth } of cross.length > 0 ? cross : fitting) {
      if (!best || cardWidth > best.cardWidth + SAME) {
        best = { combo, cardWidth, fits: true };
      }
    }
    if (best) return best;
  }

  const narrow = all.filter(({ need }) => need.width * M.cardWidthMin <= width);
  const narrowCross = narrow.filter(({ combo }) => combo.table === "cross");
  const pool =
    narrowCross.length > 0 ? narrowCross : narrow.length > 0 ? narrow : all;
  const measure = (each: (typeof all)[number]): number =>
    narrow.length > 0
      ? pixelsAt(each.need.height, M.cardWidthMin)
      : each.need.width;
  let least: (typeof all)[number] | undefined;
  for (const each of pool) {
    if (!least || measure(each) < measure(least) - SAME) least = each;
  }
  return {
    combo: (least ?? at(all, 0)).combo,
    cardWidth: M.cardWidthMin,
    fits: false,
  };
}

// ---------------------------------------------------------------------------
// The swept cases, laid out once.

interface Case {
  width: number;
  height: number;
  hand: HandRowCounts | null;
  layout: TableLayout;
}

function hands(): (HandRowCounts | null)[] {
  const result: (HandRowCounts | null)[] = [null, { top: 0, bottom: 0 }];
  for (let n = 1; n <= 13; n++) result.push({ top: n, bottom: 0 });
  for (let a = 1; a <= 13; a++) {
    for (const b of new Set([1, a - 1, a])) {
      if (b >= 1 && b <= a) result.push({ top: a, bottom: b });
    }
  }
  // Rows as a hand being played leaves them: either may be the shorter, or
  // the top empty.
  for (let b = 1; b <= 13; b++) {
    for (const a of new Set([0, 1, b - 1])) {
      if (a >= 0 && a < b) result.push({ top: a, bottom: b });
    }
  }
  return result;
}

const WIDTHS = range(150, 1600, 50);
const HEIGHTS = range(150, 1600, 50);
const caseKey = (w: number, h: number, hand: HandRowCounts | null): string =>
  `${String(w)}|${String(h)}|${JSON.stringify(hand)}`;

let cache: { list: Case[]; byKey: Map<string, Case> } | undefined;

function swept(): { list: Case[]; byKey: Map<string, Case> } {
  if (cache) return cache;
  const list: Case[] = [];
  const byKey = new Map<string, Case>();
  for (const hand of hands()) {
    for (const width of WIDTHS) {
      for (const height of HEIGHTS) {
        const each = {
          width,
          height,
          hand,
          layout: layoutTable({ width, height, hand }),
        };
        list.push(each);
        byKey.set(caseKey(width, height, hand), each);
      }
    }
  }
  cache = { list, byKey };
  return cache;
}

function lookup(w: number, h: number, hand: HandRowCounts | null): TableLayout {
  const found = swept().byKey.get(caseKey(w, h, hand));
  if (!found) throw new Error("case not swept");
  return found.layout;
}

/** Runs a check over every swept case, and reports the first that fail. */
function forEveryCase(
  check: (each: Case, fail: (what: string) => void) => void,
) {
  const bad: string[] = [];
  for (const each of swept().list) {
    check(each, (what) => {
      bad.push(
        `${what} @ ${String(each.width)}x${String(each.height)} hand=${JSON.stringify(each.hand)}`,
      );
    });
  }
  expect(bad.slice(0, 5)).toEqual([]);
}

/**
 * Whether a layout given more room than another keeps cards at least as
 * large, or smaller only where the cross table has taken over from the
 * stacked one, and by no more than that preference allows.
 */
function noSmaller(before: TableLayout, after: TableLayout): boolean {
  if (after.cardWidth >= before.cardWidth - TOL) return true;
  return (
    before.table === "stacked" &&
    after.table === "cross" &&
    after.cardWidth >= CROSS_PREFERENCE * before.cardWidth - TOL
  );
}

function seatList(layout: TableLayout): Rect[] {
  return POSITIONS.map((p) => layout.seats[p]);
}

function rowsOf(each: Case): CardPlace[][] {
  const { hand, layout } = each;
  if (!hand || !layout.hand) return [];
  if (layout.hand.rows === 2) {
    return [
      layout.hand.cards.slice(0, hand.top),
      layout.hand.cards.slice(hand.top),
    ];
  }
  return [layout.hand.cards];
}

// ---------------------------------------------------------------------------

describe("POSITIONS", () => {
  test("run clockwise from the viewer", () => {
    expect([...POSITIONS]).toEqual(["bottom", "left", "top", "right"]);
  });
});

describe("layoutTable: the choice", () => {
  test("gives the same layout for the same input", () => {
    for (const hand of hands()) {
      const space = { width: 777, height: 555, hand };
      expect(layoutTable(space)).toEqual(layoutTable(space));
    }
  });

  test("uses the combination with the largest card, or the cross table if its card is at least CROSS_PREFERENCE of that; between equals the cross table, then the pills in the corners, then one row", () => {
    forEveryCase(({ width, height, hand, layout }, fail) => {
      const want = expectedChoice(width, height, hand);
      if (!want.fits) return;
      if (!layout.fits) fail("should fit");
      if (!near(layout.cardWidth, want.cardWidth)) {
        fail(
          `cardWidth ${String(layout.cardWidth)} not ${String(want.cardWidth)}`,
        );
      }
      if (layout.table !== want.combo.table) fail(`table ${layout.table}`);
      if (layout.trick !== want.combo.trick) fail(`trick ${layout.trick}`);
      if (layout.pills.place !== want.combo.pills) fail(layout.pills.place);
      if ((layout.hand?.rows ?? 0) !== want.combo.rows) fail("hand rows");
    });
  });

  test("a card is between cardWidthMin and cardWidthMax and cardHeight follows from its width", () => {
    forEveryCase(({ layout }, fail) => {
      if (layout.cardWidth > M.cardWidthMax + TOL) fail("over the largest");
      if (layout.cardWidth < M.cardWidthMin - TOL) fail("under the smallest");
      if (!near(layout.cardHeight, M.cardHeight * layout.cardWidth)) {
        fail("cardHeight");
      }
    });
  });

  test("with room to spare the cards are cardWidthMax, the cross table, the cross trick and one row", () => {
    const big = layoutTable({
      width: 1600,
      height: 1600,
      hand: { top: 7, bottom: 6 },
    });
    expect(big.fits).toBe(true);
    expect(big.cardWidth).toBeCloseTo(M.cardWidthMax, 6);
    expect(big.table).toBe("cross");
    expect(big.trick).toBe("cross");
    expect(big.hand?.rows).toBe(1);
  });

  test("the trick follows the table: the cross with the cross, the row with the stacked", () => {
    forEveryCase(({ layout }, fail) => {
      const want = layout.table === "cross" ? "cross" : "row";
      if (layout.trick !== want) fail(`${layout.table} with ${layout.trick}`);
    });
  });

  test("a wide, short space gets the cross table, though the stacked would allow larger cards", () => {
    // Exactly tall enough for the stacked table at the largest card, which
    // the cross, being taller, cannot reach, but comes within
    // CROSS_PREFERENCE of.
    const stacked: Combo = {
      table: "stacked",
      trick: "row",
      pills: "corners",
      rows: 0,
    };
    const cross: Combo = { ...stacked, table: "cross", trick: "cross" };
    const height = pixelsAt(needs(stacked, null).height, M.cardWidthMax);
    const crossNeeds = needs(cross, null).height;
    const crossCard = (height - crossNeeds.px) / crossNeeds.cards;
    expect(crossCard).toBeLessThan(M.cardWidthMax);
    expect(crossCard).toBeGreaterThanOrEqual(CROSS_PREFERENCE * M.cardWidthMax);

    const layout = layoutTable({ width: 1600, height, hand: null });
    expect(layout.fits).toBe(true);
    expect(layout.table).toBe("cross");
    expect(layout.cardWidth).toBeCloseTo(crossCard, 6);
  });

  test("the stacked table is used when only it is narrow enough for the largest card", () => {
    const wide: Combo = {
      table: "cross",
      trick: "cross",
      pills: "strip",
      rows: 0,
    };
    const narrow: Combo = {
      table: "stacked",
      trick: "row",
      pills: "corners",
      rows: 0,
    };
    const between =
      ((needs(wide, null).width + needs(narrow, null).width) / 2) *
      M.cardWidthMax;
    const layout = layoutTable({ width: between, height: 1600, hand: null });
    expect(layout.fits).toBe(true);
    expect(layout.table).toBe("stacked");
    expect(layout.trick).toBe("row");
    expect(layout.cardWidth).toBeCloseTo(M.cardWidthMax, 6);
  });

  test("when nothing fits the cards are cardWidthMin, and the page scrolls down rather than sideways", () => {
    forEveryCase(({ width, height, hand, layout }, fail) => {
      const want = expectedChoice(width, height, hand);
      if (want.fits) return;
      if (layout.fits) fail("should not fit");
      if (!near(layout.cardWidth, M.cardWidthMin)) fail("cardWidth");
      if (layout.table !== want.combo.table) fail(`table ${layout.table}`);
      if (layout.trick !== want.combo.trick) fail(`trick ${layout.trick}`);
      if (layout.pills.place !== want.combo.pills) fail(layout.pills.place);
      if ((layout.hand?.rows ?? 0) !== want.combo.rows) fail("hand rows");
    });
  });

  test("a space too small for any combination, and one too short but wide, do not fit", () => {
    for (const space of [
      { width: 150, height: 150 },
      { width: 1600, height: 150 },
    ]) {
      const layout = layoutTable({ ...space, hand: null });
      expect(layout.fits).toBe(false);
      expect(layout.cardWidth).toBeCloseTo(M.cardWidthMin, 6);
    }
  });

  test("more space never makes the cards smaller, except by less than 1 - CROSS_PREFERENCE where the cross table takes over", () => {
    const bad: string[] = [];
    for (const hand of hands()) {
      for (const h of HEIGHTS) {
        for (let i = 1; i < WIDTHS.length; i++) {
          const narrower = lookup(at(WIDTHS, i - 1), h, hand);
          const wider = lookup(at(WIDTHS, i), h, hand);
          if (!noSmaller(narrower, wider)) {
            bad.push(
              `width ${String(at(WIDTHS, i))}x${String(h)} ${JSON.stringify(hand)}`,
            );
          }
        }
      }
      for (const w of WIDTHS) {
        for (let i = 1; i < HEIGHTS.length; i++) {
          const shorter = lookup(w, at(HEIGHTS, i - 1), hand);
          const taller = lookup(w, at(HEIGHTS, i), hand);
          if (!noSmaller(shorter, taller)) {
            bad.push(
              `height ${String(w)}x${String(at(HEIGHTS, i))} ${JSON.stringify(hand)}`,
            );
          }
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("fewer cards never make the cards smaller, except by less than 1 - CROSS_PREFERENCE where the cross table takes over", () => {
    const bad: string[] = [];
    const fewer = (hand: HandRowCounts): HandRowCounts[] => {
      const result: HandRowCounts[] = [];
      // A card removed from either row.
      if (hand.top > 0) result.push({ top: hand.top - 1, bottom: hand.bottom });
      if (hand.bottom > 0)
        result.push({ top: hand.top, bottom: hand.bottom - 1 });
      return result;
    };
    for (const hand of hands()) {
      if (!hand) continue;
      for (const w of WIDTHS) {
        for (const h of HEIGHTS) {
          const more = lookupOrLayout(w, h, hand);
          for (const less of fewer(hand)) {
            if (!noSmaller(more, lookupOrLayout(w, h, less))) {
              bad.push(
                `${String(w)}x${String(h)} ${JSON.stringify(hand)} -> ${JSON.stringify(less)}`,
              );
            }
          }
          const watcher = lookup(w, h, null);
          if (!noSmaller(more, watcher)) {
            bad.push(
              `${String(w)}x${String(h)} watching vs ${JSON.stringify(hand)}`,
            );
          }
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });
});

function lookupOrLayout(
  w: number,
  h: number,
  hand: HandRowCounts,
): TableLayout {
  const found = swept().byKey.get(caseKey(w, h, hand));
  return found ? found.layout : layoutTable({ width: w, height: h, hand });
}

describe("layoutTable: nothing outside the size", () => {
  test("every seat, the trick area, the trick box, the hand and its cards are inside size", () => {
    forEveryCase(({ layout }, fail) => {
      const whole: Rect = { x: 0, y: 0, ...layout.size };
      for (const p of POSITIONS) {
        if (!within(layout.seats[p], whole)) fail(`seat ${p}`);
      }
      if (!within(layout.trickArea, whole)) fail("trickArea");
      if (!within(layout.trickBox, whole)) fail("trickBox");
      if (layout.hand) {
        if (!within(layout.hand.panel, whole)) fail("hand panel");
        if (!within(layout.hand.strip, whole)) fail("hand strip");
        if (!within(layout.hand.area, whole)) fail("hand area");
        for (const card of layout.hand.cards) {
          const place = {
            x: card.x,
            y: card.y,
            width: layout.cardWidth,
            height: layout.cardHeight,
          };
          if (!within(place, whole)) fail("hand card");
        }
      }
    });
  });

  test("when the table fits, size is no larger than the space", () => {
    forEveryCase(({ width, height, layout }, fail) => {
      if (!layout.fits) return;
      if (layout.size.width > width + TOL) fail("wider than the space");
      if (layout.size.height > height + TOL) fail("taller than the space");
    });
  });

  test("size has room for what the chosen combination needs", () => {
    forEveryCase(({ hand, layout }, fail) => {
      const need = needs(
        {
          table: layout.table,
          trick: layout.trick,
          pills: layout.pills.place,
          rows: layout.hand?.rows ?? 0,
        },
        hand,
      );
      if (layout.size.width < need.width * layout.cardWidth - TOL)
        fail("width");
      if (layout.size.height < pixelsAt(need.height, layout.cardWidth) - TOL)
        fail("height");
    });
  });
});

describe("layoutTable: the seats", () => {
  test("no two seats overlap, and none overlaps the trick area or the hand", () => {
    forEveryCase(({ layout }, fail) => {
      const seats = seatList(layout);
      for (let i = 0; i < seats.length; i++) {
        for (let j = i + 1; j < seats.length; j++) {
          if (overlap(at(seats, i), at(seats, j)))
            fail(`seats ${String(i)} ${String(j)}`);
        }
        if (overlap(at(seats, i), layout.trickArea))
          fail("seat over trick area");
        if (layout.hand && overlap(at(seats, i), layout.hand.area)) {
          fail("seat over hand");
        }
      }
      if (layout.hand && overlap(layout.trickArea, layout.hand.area)) {
        fail("trick area over hand");
      }
    });
  });

  test("in the cross table top is above and bottom below the trick area, centred on it; left and right are beside it, centred on its height", () => {
    forEveryCase(({ layout }, fail) => {
      if (layout.table !== "cross") return;
      const { top, bottom, left, right: east } = layout.seats;
      const area = layout.trickArea;
      const centreX = area.x + area.width / 2;
      const centreY = area.y + area.height / 2;
      if (bottomOf(top) > area.y + TOL) fail("top not above");
      if (bottom.y < bottomOf(area) - TOL) fail("bottom not below");
      if (!near(top.x + top.width / 2, centreX)) fail("top not centred");
      if (!near(bottom.x + bottom.width / 2, centreX))
        fail("bottom not centred");
      if (right(left) > area.x + TOL) fail("left not beside");
      if (east.x < right(area) - TOL) fail("right not beside");
      if (!near(left.y + left.height / 2, centreY)) fail("left not centred");
      if (!near(east.y + east.height / 2, centreY)) fail("right not centred");
      for (const p of POSITIONS) {
        const seat = layout.seats[p];
        if (!near(seat.width, M.seatWidth * layout.cardWidth))
          fail("seat width");
        if (!near(seat.height, M.seatHeight * layout.cardWidth))
          fail("seat height");
      }
    });
  });

  test("in the cross table the trick area takes the width between the side seats, up to the widest row of a trick and its padding, and the whole is centred across the space", () => {
    forEveryCase(({ layout }, fail) => {
      if (layout.table !== "cross") return;
      const c = layout.cardWidth;
      const { top, bottom, left, right: east } = layout.seats;
      const area = layout.trickArea;
      const between = layout.size.width - 2 * M.seatWidth * c - 2 * M.gap * c;
      const widest = (1 + 3 * M.trickRowStepMax + 2 * M.trickPadding) * c;
      if (!near(area.width, Math.min(between, widest))) fail("area width");
      if (!near(left.x - 0, layout.size.width - right(east)))
        fail("not centred across the space");
      if (!near(area.x - right(left), M.gap * c)) fail("gap left");
      if (!near(east.x - right(area), M.gap * c)) fail("gap right");
      if (!near(top.y, 0)) fail("top seat not at the top");
      if (!near(area.y - bottomOf(top), M.gap * c)) fail("gap above");
      if (!near(bottom.y - bottomOf(area), M.gap * c)) fail("gap below");
      const need = trickAreaNeeds({
        trick: layout.trick,
        pills: layout.pills.place,
      });
      if (!near(area.height, need.height * c)) fail("area height");
    });
  });

  test("in the stacked table the seats are two rows of two: bottom then left, top then right, each at most seatWidthMax and filling half the width", () => {
    forEveryCase(({ layout }, fail) => {
      if (layout.table !== "stacked") return;
      const { bottom, left, top, right: east } = layout.seats;
      const c = layout.cardWidth;
      if (!near(bottom.y, left.y)) fail("first row");
      if (!near(top.y, east.y)) fail("second row");
      if (top.y < bottomOf(bottom) - TOL) fail("second row not below");
      if (!near(top.x, bottom.x)) fail("first column");
      if (!near(east.x, left.x)) fail("second column");
      if (left.x < right(bottom) - TOL) fail("left not after bottom");
      for (const p of POSITIONS) {
        const seat = layout.seats[p];
        if (!near(seat.width, bottom.width)) fail("seat widths differ");
        const wanted = Math.min(
          M.seatWidthMax * c,
          (layout.size.width - M.gap * c) / 2,
        );
        if (!near(seat.width, wanted)) fail("seat width");
        if (!near(seat.height, M.seatHeight * c)) fail("seat height");
      }
      if (!near(left.x - right(bottom), M.gap * c)) fail("gap between seats");
      if (!near(bottom.x, layout.size.width - right(left)))
        fail("pair not centred");
      if (!near(bottom.y, 0)) fail("first row not at the top");
      if (!near(top.y - bottomOf(bottom), M.gap * c)) fail("gap between rows");
      if (!near(layout.trickArea.y - bottomOf(top), M.gap * c))
        fail("gap above the trick area");
    });
  });

  test("in the stacked table the trick area is the table's full width, below the seats", () => {
    forEveryCase(({ layout }, fail) => {
      if (layout.table !== "stacked") return;
      if (!near(layout.trickArea.x, 0)) fail("x");
      if (!near(layout.trickArea.width, layout.size.width)) fail("width");
      if (layout.trickArea.y < bottomOf(layout.seats.top) - TOL) fail("below");
    });
  });
});

describe("layoutTable: the trick area and box", () => {
  test("the box is inside the area with trickPadding on every side, and centred across it", () => {
    forEveryCase(({ layout }, fail) => {
      const pad = M.trickPadding * layout.cardWidth;
      const area = layout.trickArea;
      const box = layout.trickBox;
      if (box.x < area.x + pad - TOL) fail("left padding");
      if (box.y < area.y + pad - TOL) fail("top padding");
      if (right(box) > right(area) - pad + TOL) fail("right padding");
      if (bottomOf(box) > bottomOf(area) - pad + TOL) fail("bottom padding");
      if (!near(box.x + box.width / 2, area.x + area.width / 2)) {
        fail("not centred");
      }
    });
  });

  test("the box is the one trickBoxSize gives for the area's width less the padding on both sides, or less the pills in the corners; trickPadding below the area's top, or below the strip", () => {
    forEveryCase(({ layout }, fail) => {
      const c = layout.cardWidth;
      const corners = layout.pills.place === "corners";
      const side = (corners ? PILL_SPAN : M.trickPadding) * c;
      const box = trickBoxSize(
        layout.trick,
        c,
        layout.trickArea.width - 2 * side,
      );
      if (!near(layout.trickBox.width, box.width)) fail("width");
      if (!near(layout.trickBox.height, box.height)) fail("height");
      const top = (corners ? M.trickPadding : STRIP_TOP) * c;
      if (!near(layout.trickBox.y - layout.trickArea.y, top)) fail("y");
    });
  });
});

describe("layoutTable: the pills", () => {
  test("bids at the top left and trump at the top right of the trick area, trickPillInset from its edges, trickPillWidth by trickPillHeight", () => {
    forEveryCase(({ layout }, fail) => {
      const c = layout.cardWidth;
      const area = layout.trickArea;
      const inset = M.trickPillInset * c;
      const { bids, trump } = layout.pills;
      for (const pill of [bids, trump]) {
        if (!near(pill.width, M.trickPillWidth * c)) fail("width");
        if (!near(pill.height, M.trickPillHeight * c)) fail("height");
        if (!near(pill.y - area.y, inset)) fail("top");
      }
      if (!near(bids.x - area.x, inset)) fail("bids left");
      if (!near(right(area) - right(trump), inset)) fail("trump right");
      if (right(bids) > trump.x - TOL) fail("pills overlap");
    });
  });

  test("no pill lies over any card or label of the trick, wherever its cards may go", () => {
    // Every position played, each card moved its furthest either way: the
    // rectangle a card may take is the one covering both.
    const most = Object.fromEntries(
      POSITIONS.map((p) => [p, M.trickJitter]),
    ) as Record<Position, number>;
    const least = Object.fromEntries(
      POSITIONS.map((p) => [p, -M.trickJitter]),
    ) as Record<Position, number>;
    forEveryCase(({ layout }, fail) => {
      const c = layout.cardWidth;
      const box = layout.trickBox;
      const card = { width: c, height: layout.cardHeight };
      const [one, other] = [most, least].map((jitter) =>
        placeTrick(layout.trick, c, box, POSITIONS, jitter),
      );
      if (!one || !other) return;
      const taken: Rect[] = [];
      one.forEach((a, i) => {
        const b = at(other, i);
        const x = Math.min(a.x, b.x);
        const y = Math.min(a.y, b.y);
        taken.push({
          x: box.x + x,
          y: box.y + y,
          width: Math.max(a.x, b.x) - x + card.width,
          height: Math.max(a.y, b.y) - y + card.height,
        });
        if (a.label) {
          taken.push({
            ...a.label,
            x: box.x + a.label.x,
            y: box.y + a.label.y,
          });
        }
      });
      for (const pill of [layout.pills.bids, layout.pills.trump]) {
        if (taken.some((each) => overlap(each, pill))) {
          fail(`${layout.trick} ${layout.pills.place}`);
        }
      }
    });
  });

  test("the cross table, given room, keeps its pills in the corners", () => {
    const big = layoutTable({ width: 1600, height: 1600, hand: null });
    expect(big.table).toBe("cross");
    expect(big.pills.place).toBe("corners");
  });

  test("a stacked table too narrow for the row and the pills beside it puts them in a strip", () => {
    // Narrower than the row and two pills at the smallest card, but wide
    // enough for the row and the seats alone.
    const narrow: Combo = {
      table: "stacked",
      trick: "row",
      pills: "strip",
      rows: 0,
    };
    const width = needs(narrow, null).width * M.cardWidthMin;
    const layout = layoutTable({ width, height: 1600, hand: null });
    expect(layout.table).toBe("stacked");
    expect(layout.pills.place).toBe("strip");
  });
});

describe("layoutTable: the hand", () => {
  test("someone watching has no hand and no place is kept for one", () => {
    const watching = layoutTable({ width: 1600, height: 1600, hand: null });
    const empty = layoutTable({
      width: 1600,
      height: 1600,
      hand: { top: 0, bottom: 0 },
    });
    expect(watching.hand).toBeNull();
    expect(watching.cardWidth).toBeCloseTo(empty.cardWidth, 6);
    expect(empty.size.height - watching.size.height).toBeCloseTo(
      (M.gap + M.cardHeight + M.handChosenRise + M.handPadding) *
        empty.cardWidth +
        STRIP_PX,
      6,
    );
  });

  test("someone watching needs no pixels down: their table is as tall as its cards alone need", () => {
    forEveryCase(({ hand, layout }, fail) => {
      if (hand !== null) return;
      const need = needs(
        {
          table: layout.table,
          trick: layout.trick,
          pills: layout.pills.place,
          rows: 0,
        },
        null,
      );
      if (need.height.px !== 0) fail("model needs pixels");
      if (!near(layout.size.height, need.height.cards * layout.cardWidth))
        fail("height");
    });
  });

  test("an empty hand keeps the place of one row, so nothing moves when the last card is played", () => {
    const bad: string[] = [];
    for (const w of WIDTHS) {
      for (const h of HEIGHTS) {
        const empty = lookup(w, h, { top: 0, bottom: 0 });
        const one = lookup(w, h, { top: 1, bottom: 0 });
        expect(empty.hand?.rows).toBe(1);
        expect(empty.hand?.cards).toEqual([]);
        const { hand: emptyHand, ...emptyRest } = empty;
        const { hand: oneHand, ...oneRest } = one;
        if (JSON.stringify(emptyRest) !== JSON.stringify(oneRest)) {
          bad.push(`${String(w)}x${String(h)}: table`);
        }
        if (JSON.stringify(emptyHand?.area) !== JSON.stringify(oneHand?.area)) {
          bad.push(`${String(w)}x${String(h)}: hand area`);
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("a hand has one place for each card, in one row when bottom is 0 and in at most two otherwise", () => {
    forEveryCase((each, fail) => {
      const { hand, layout } = each;
      if (!hand) {
        if (layout.hand !== null) fail("hand for a watcher");
        return;
      }
      if (!layout.hand) {
        fail("no hand");
        return;
      }
      if (layout.hand.cards.length !== hand.top + hand.bottom)
        fail("card count");
      if (hand.bottom === 0 && layout.hand.rows !== 1)
        fail("two rows without a bottom");
    });
  });

  test("the hand's panel is a gap below everything else and reaches the padding below the area; the strip and area sit inside it", () => {
    forEveryCase(({ layout }, fail) => {
      if (!layout.hand) return;
      const { area, strip, panel, rows } = layout.hand;
      const c = layout.cardWidth;
      const pad = M.handPadding * c;
      const lowest = Math.max(
        bottomOf(layout.trickArea),
        ...seatList(layout).map(bottomOf),
      );
      if (!near(panel.y, lowest + M.gap * c))
        fail("panel not a gap below everything else");
      if (!near(panel.x, 0) || !near(panel.width, layout.size.width))
        fail("panel not the table's full width");
      if (!near(bottomOf(panel), bottomOf(area) + pad))
        fail("panel does not reach the padding below the area");
      if (!near(bottomOf(panel), layout.size.height))
        fail("size does not end at the panel's bottom");
      if (!near(strip.x, pad)) fail("strip x");
      if (!near(strip.width, layout.size.width - 2 * pad)) fail("strip width");
      if (!near(strip.y, panel.y + SPACING.stripAbove)) fail("strip y");
      if (!near(strip.height, SPACING.stripHeight)) fail("strip height");
      if (!near(right(panel) - right(strip), pad)) fail("strip right");
      if (!near(area.x - panel.x, pad)) fail("area x");
      if (!near(right(panel) - right(area), pad)) fail("area right");
      if (!near(area.y, bottomOf(strip) + M.handChosenRise * c))
        fail("area not handChosenRise below the strip");
      const high = (M.cardHeight + (rows === 2 ? M.handRowOffset : 0)) * c;
      if (!near(area.height, high)) fail("height");
    });
  });

  test("each row is centred, its cards are evenly spaced between handStepMin and handStepMax, and a loose row is not spread", () => {
    forEveryCase((each, fail) => {
      const { layout } = each;
      const area = layout.hand?.area;
      if (!area) return;
      const c = layout.cardWidth;
      for (const row of rowsOf(each)) {
        if (row.length === 0) continue;
        const first = at(row, 0);
        const last = at(row, row.length - 1);
        if (!near(first.x + last.x + c, 2 * area.x + area.width))
          fail("not centred");
        for (const place of row) {
          if (!near(place.y, first.y)) fail("row not level");
        }
        if (row.length < 2) continue;
        const step = at(row, 1).x - first.x;
        for (let i = 1; i < row.length; i++) {
          if (!near(at(row, i).x - at(row, i - 1).x, step)) fail("uneven");
        }
        if (step < M.handStepMin * c - TOL) fail("closer than handStepMin");
        if (step > M.handStepMax * c + TOL) fail("further than handStepMax");
        const wanted = Math.min(
          Math.max((area.width - c) / (row.length - 1), M.handStepMin * c),
          M.handStepMax * c,
        );
        if (!near(step, wanted)) fail("not as far apart as the width allows");
      }
    });
  });

  test("a row cannot be loosened beyond handStepMax: a short hand in a big space has its cards handStepMax apart", () => {
    const layout = layoutTable({
      width: 1600,
      height: 1600,
      hand: { top: 3, bottom: 0 },
    });
    const cards = layout.hand?.cards ?? [];
    expect(cards).toHaveLength(3);
    expect(at(cards, 1).x - at(cards, 0).x).toBeCloseTo(
      M.handStepMax * layout.cardWidth,
      6,
    );
  });

  test("at one card size and number of rows, the distance in pixels never grows as the space narrows", () => {
    const bad: string[] = [];
    // The first row's distance, or undefined when it has under two cards.
    const stepOf = (
      l: TableLayout,
      hand: HandRowCounts,
    ): number | undefined => {
      if (!l.hand) return undefined;
      // The first row with two cards or more.
      let start: number | undefined;
      if (l.hand.rows === 1) {
        if (l.hand.cards.length >= 2) start = 0;
      } else if (hand.top >= 2) {
        start = 0;
      } else if (hand.bottom >= 2) {
        start = hand.top;
      }
      if (start === undefined) return undefined;
      return at(l.hand.cards, start + 1).x - at(l.hand.cards, start).x;
    };
    const compare = (
      narrow: TableLayout,
      wide: TableLayout,
      hand: HandRowCounts,
      note: string,
    ): void => {
      if (
        !narrow.hand ||
        !wide.hand ||
        narrow.hand.rows !== wide.hand.rows ||
        !near(narrow.cardWidth, wide.cardWidth)
      ) {
        return;
      }
      const a = stepOf(narrow, hand);
      const b = stepOf(wide, hand);
      if (a !== undefined && b !== undefined && a > b + TOL) {
        bad.push(`${note} ${JSON.stringify(hand)}`);
      }
    };
    for (const hand of hands()) {
      if (!hand) continue;
      for (const h of HEIGHTS) {
        for (let i = 1; i < WIDTHS.length; i++) {
          compare(
            lookup(at(WIDTHS, i - 1), h, hand),
            lookup(at(WIDTHS, i), h, hand),
            hand,
            `width ${String(at(WIDTHS, i - 1))}x${String(h)}`,
          );
        }
      }
      for (const w of WIDTHS) {
        for (let i = 1; i < HEIGHTS.length; i++) {
          compare(
            lookup(w, at(HEIGHTS, i - 1), hand),
            lookup(w, at(HEIGHTS, i), hand),
            hand,
            `height ${String(w)}x${String(at(HEIGHTS, i - 1))}`,
          );
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("each card lies over the one to its left and the bottom row over the top: z rises along the top row and on along the bottom", () => {
    forEveryCase(({ layout }, fail) => {
      const cards = layout.hand?.cards ?? [];
      for (let i = 1; i < cards.length; i++) {
        if (at(cards, i).z <= at(cards, i - 1).z) fail("z does not rise");
      }
    });
  });

  test("in two rows the places are the top row left to right, then the bottom row, which starts handRowOffset below", () => {
    forEveryCase((each, fail) => {
      const { hand, layout } = each;
      if (!hand || layout.hand?.rows !== 2) return;
      const [top, bottom] = rowsOf(each);
      if (!top || !bottom) {
        fail("rows missing");
        return;
      }
      // Either row may be the shorter, or empty.
      for (const row of [top, bottom]) {
        for (let i = 1; i < row.length; i++) {
          if (at(row, i).x <= at(row, i - 1).x) fail("not left to right");
        }
      }
      const offset = M.handRowOffset * layout.cardWidth;
      if (top.length > 0 && bottom.length > 0) {
        if (!near(at(bottom, 0).y - at(top, 0).y, offset)) fail("row offset");
      }
      if (top.length > 0 && at(top, 0).y < layout.hand.area.y - TOL)
        fail("above the area");
      if (bottom.length > 0) {
        if (at(bottom, 0).y < layout.hand.area.y + offset - TOL)
          fail("bottom row not handRowOffset below the top of the area");
        if (
          at(bottom, 0).y + layout.cardHeight >
          bottomOf(layout.hand.area) + TOL
        ) {
          fail("below the area");
        }
      }
    });
  });

  test("in one row every card of the hand is in it, left to right", () => {
    forEveryCase((each, fail) => {
      const { hand, layout } = each;
      if (!hand || layout.hand?.rows !== 1) return;
      const cards = layout.hand.cards;
      for (let i = 1; i < cards.length; i++) {
        if (at(cards, i).x <= at(cards, i - 1).x) fail("not left to right");
        if (!near(at(cards, i).y, at(cards, 0).y)) fail("not one row");
      }
    });
  });
});

// ---------------------------------------------------------------------------

describe("layoutTable: the pictures", () => {
  /** The space between each side of the trick area and the trick's box. */
  const sides = (layout: TableLayout) => ({
    left: layout.trickBox.x - layout.trickArea.x,
    right: right(layout.trickArea) - right(layout.trickBox),
  });

  test("each is pictureWidth by pictureHeight card widths, or there are none", () => {
    forEveryCase(({ layout }, fail) => {
      if (layout.pictures === null) return;
      const c = layout.cardWidth;
      for (const picture of [layout.pictures.left, layout.pictures.right]) {
        if (!near(picture.width, M.pictureWidth * c)) fail("width");
        if (!near(picture.height, M.pictureHeight * c)) fail("height");
      }
    });
  });

  test("the stacked table never has them", () => {
    forEveryCase(({ layout }, fail) => {
      if (layout.table === "stacked" && layout.pictures !== null) {
        fail("pictures in a stacked table");
      }
    });
  });

  test("the cross table has them exactly when the space beside the trick's box is at least pictureWidth + 2 x pictureClear card widths", () => {
    let withPictures = 0;
    let without = 0;
    forEveryCase(({ layout }, fail) => {
      if (layout.table !== "cross") return;
      const c = layout.cardWidth;
      const need = (M.pictureWidth + 2 * M.pictureClear) * c;
      const { left, right: east } = sides(layout);
      if (!near(left, east)) fail("box not centred");
      const space = Math.min(left, east);
      // Within the tolerance of the boundary the specification is silent on
      // rounding; elsewhere it is exact.
      if (space >= need + TOL) {
        withPictures++;
        if (layout.pictures === null) fail("no pictures with room");
      } else if (space < need - TOL) {
        without++;
        if (layout.pictures !== null) fail("pictures without room");
      }
    });
    // The sweep reaches both outcomes, so neither branch is vacuous.
    expect(withPictures).toBeGreaterThan(0);
    expect(without).toBeGreaterThan(0);
  });

  test("each is centred across the space between its side of the trick area and the trick's box, and down the space between the pills' lower edge and the trick area's lower edge", () => {
    forEveryCase(({ layout }, fail) => {
      const pictures = layout.pictures;
      if (!pictures) return;
      const area = layout.trickArea;
      const box = layout.trickBox;
      const leftCentre = (area.x + box.x) / 2;
      const rightCentre = (right(box) + right(area)) / 2;
      if (!near(pictures.left.x + pictures.left.width / 2, leftCentre))
        fail("left not centred across");
      if (!near(pictures.right.x + pictures.right.width / 2, rightCentre))
        fail("right not centred across");
      const pillsBottom = bottomOf(layout.pills.bids);
      const downCentre = (pillsBottom + bottomOf(area)) / 2;
      for (const picture of [pictures.left, pictures.right]) {
        if (!near(picture.y + picture.height / 2, downCentre))
          fail("not centred down");
      }
    });
  });

  test("each lies within the trick area and overlaps neither the trick's box nor a pill", () => {
    forEveryCase(({ layout }, fail) => {
      const pictures = layout.pictures;
      if (!pictures) return;
      for (const picture of [pictures.left, pictures.right]) {
        if (!within(picture, layout.trickArea)) fail("outside the trick area");
        if (overlap(picture, layout.trickBox)) fail("over the trick's box");
        if (overlap(picture, layout.pills.bids)) fail("over the bids pill");
        if (overlap(picture, layout.pills.trump)) fail("over the trump pill");
      }
    });
  });

  test("the left is the left of the box and the right is the right of it", () => {
    forEveryCase(({ layout }, fail) => {
      const pictures = layout.pictures;
      if (!pictures) return;
      if (right(pictures.left) > layout.trickBox.x + TOL)
        fail("left not left of the box");
      if (pictures.right.x < right(layout.trickBox) - TOL)
        fail("right not right of the box");
    });
  });

  test("a space of 1600 by 1600 with no hand has them", () => {
    const layout = layoutTable({ width: 1600, height: 1600, hand: null });
    expect(layout.pictures).not.toBeNull();
  });

  test("a space of 360 by 700 with a hand of 13 in one row has none", () => {
    const layout = layoutTable({
      width: 360,
      height: 700,
      hand: { top: 13, bottom: 0 },
    });
    expect(layout.pictures).toBeNull();
  });
});

describe("trickBoxSize", () => {
  const widths = [M.cardWidthMin, 61.5, M.cardWidthMax, 20];

  test("the box of the cross is 1 + 2 x trickCrossX + 2 x trickJitter wide and cardHeight + 2 x trickCrossY + 2 x trickJitter high, in card widths", () => {
    for (const c of widths) {
      const box = trickBoxSize("cross", c);
      expect(box.width).toBeCloseTo(
        c * (1 + 2 * M.trickCrossX + 2 * M.trickJitter),
        6,
      );
      expect(box.height).toBeCloseTo(
        c * (M.cardHeight + 2 * M.trickCrossY + 2 * M.trickJitter),
        6,
      );
    }
  });

  test("the box of the row grows with the width given, from 1 + 3 x trickRowStepMin to 1 + 3 x trickRowStepMax card widths, and is max(trickRowRaise) + cardHeight + trickLabelGap + trickLabelHeight high", () => {
    const least = 1 + 3 * M.trickRowStepMin;
    const most = 1 + 3 * M.trickRowStepMax;
    for (const c of widths) {
      const rooms = [
        0,
        c,
        least * c,
        (least + most) * c * 0.5,
        most * c,
        most * c * 3,
        Infinity,
      ];
      for (const room of rooms) {
        const box = trickBoxSize("row", c, room);
        expect(box.width).toBeCloseTo(
          c * Math.min(Math.max(room / c, least), most),
          6,
        );
        expect(box.height).toBeCloseTo(
          c * (MAX_RAISE + M.cardHeight + M.trickLabelGap + M.trickLabelHeight),
          6,
        );
      }
      expect(trickBoxSize("row", c).width).toBeCloseTo(c * most, 6);
    }
  });

  test("the row's cards always overlap, however wide the box", () => {
    for (const c of widths) {
      for (const room of [0, c * 4, Infinity]) {
        const box = trickBoxSize("row", c, room);
        expect((box.width - c) / 3).toBeLessThan(c);
      }
    }
  });

  test("the row is shorter than the cross, and wider", () => {
    for (const c of widths) {
      const cross = trickBoxSize("cross", c);
      const row = trickBoxSize("row", c, 0);
      expect(row.height).toBeLessThan(cross.height);
      expect(row.width).toBeGreaterThan(cross.width);
    }
  });
});

describe("placeTrick", () => {
  function sequences(): Position[][] {
    const result: Position[][] = [[]];
    const extend = (so: Position[]): void => {
      for (const p of POSITIONS) {
        if (so.includes(p)) continue;
        const next = [...so, p];
        result.push(next);
        extend(next);
      }
    };
    extend([]);
    return result;
  }

  const sizes = [M.cardWidthMin, 70, M.cardWidthMax, 24];

  test("the cards come back in the order played, each over the ones before", () => {
    for (const arrangement of ["cross", "row"] as const) {
      for (const c of sizes) {
        const box = trickBoxSize(arrangement, c, 1000);
        for (const played of sequences()) {
          const places = placeTrick(arrangement, c, box, played, {
            top: 0,
            bottom: 0,
            left: 0,
            right: 0,
          });
          expect(places.map((p) => p.z)).toEqual(played.map((_, i) => i));
        }
      }
    }
  });

  test("the cross: each card is centred in the box and moved towards its seat by trickCrossX or trickCrossY, and by its jitter across", () => {
    const jitter = { top: 0.02, bottom: -0.04, left: 0.06, right: -0.01 };
    for (const c of sizes) {
      const box = trickBoxSize("cross", c);
      const cx = (box.width - c) / 2;
      const cy = (box.height - M.cardHeight * c) / 2;
      const want: Record<Position, { x: number; y: number }> = {
        top: { x: cx + jitter.top * c, y: cy - M.trickCrossY * c },
        bottom: { x: cx + jitter.bottom * c, y: cy + M.trickCrossY * c },
        left: { x: cx - M.trickCrossX * c, y: cy + jitter.left * c },
        right: { x: cx + M.trickCrossX * c, y: cy + jitter.right * c },
      };
      for (const played of sequences()) {
        const places = placeTrick("cross", c, box, played, jitter);
        expect(places).toHaveLength(played.length);
        played.forEach((position, i) => {
          const place = at(places, i);
          expect(place.x).toBeCloseTo(want[position].x, 6);
          expect(place.y).toBeCloseTo(want[position].y, 6);
        });
      }
    }
  });

  test("the cross without jitter leaves the cards exactly at their offsets", () => {
    for (const c of sizes) {
      const box = trickBoxSize("cross", c);
      const cx = (box.width - c) / 2;
      const cy = (box.height - M.cardHeight * c) / 2;
      const want: Record<Position, { x: number; y: number }> = {
        top: { x: cx, y: cy - M.trickCrossY * c },
        bottom: { x: cx, y: cy + M.trickCrossY * c },
        left: { x: cx - M.trickCrossX * c, y: cy },
        right: { x: cx + M.trickCrossX * c, y: cy },
      };
      const places = placeTrick("cross", c, box, POSITIONS);
      POSITIONS.forEach((position, i) => {
        expect(at(places, i).x).toBeCloseTo(want[position].x, 6);
        expect(at(places, i).y).toBeCloseTo(want[position].y, 6);
      });
    }
  });

  test("a card's place does not change as more cards are played", () => {
    const jitter = trickJitter(3, 4);
    for (const arrangement of ["cross", "row"] as const) {
      const c = 70;
      const box = trickBoxSize(arrangement, c, 1000);
      const full = placeTrick(arrangement, c, box, POSITIONS, jitter);
      for (let n = 0; n <= POSITIONS.length; n++) {
        expect(
          placeTrick(arrangement, c, box, POSITIONS.slice(0, n), jitter),
        ).toEqual(full.slice(0, n));
      }
    }
  });

  test("the cross: every card is inside the box with any allowed jitter", () => {
    const bad: string[] = [];
    const inBox = (
      c: number,
      jitter: Record<Position, number>,
      note: string,
    ): void => {
      const box = trickBoxSize("cross", c);
      for (const place of placeTrick("cross", c, box, POSITIONS, jitter)) {
        const card: Rect = {
          x: place.x,
          y: place.y,
          width: c,
          height: M.cardHeight * c,
        };
        if (!within(card, { x: 0, y: 0, ...box })) bad.push(note);
      }
    };
    const extremes = [-M.trickJitter, M.trickJitter];
    for (const c of sizes) {
      for (const top of extremes) {
        for (const bottom of extremes) {
          for (const left of extremes) {
            for (const east of extremes) {
              inBox(
                c,
                { top, bottom, left, right: east },
                `extreme ${JSON.stringify([top, bottom, left, east])}`,
              );
            }
          }
        }
      }
      for (let round = 0; round < 40; round++) {
        for (let trick = 0; trick < 14; trick++) {
          inBox(
            c,
            trickJitter(round, trick),
            `${String(round)}/${String(trick)}`,
          );
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  describe("the row", () => {
    const rowBoxes = (c: number): number[] => [
      0,
      c * (1 + 3 * M.trickRowStepMin),
      c * 3.3,
      c * 4,
      c * 50,
    ];
    const zero = { top: 0, bottom: 0, left: 0, right: 0 };

    test("the cards run left to right, evenly spaced so that four fill the box's width", () => {
      for (const c of sizes) {
        for (const room of rowBoxes(c)) {
          const box = trickBoxSize("row", c, room);
          const places = placeTrick("row", c, box, POSITIONS, zero);
          const step = (box.width - c) / 3;
          places.forEach((place, i) => {
            expect(place.x).toBeCloseTo(i * step, 6);
          });
          expect(at(places, 3).x + c).toBeCloseTo(box.width, 6);
        }
      }
    });

    test("the second and fourth cards are raised by trickRowRaise, all inside the box", () => {
      for (const c of sizes) {
        for (const room of rowBoxes(c)) {
          const box = trickBoxSize("row", c, room);
          const places = placeTrick("row", c, box, POSITIONS, zero);
          M.trickRowRaise.forEach((raise, i) => {
            // Raised is higher, so a smaller y; the lowest card is one
            // that is not raised.
            expect(at(places, i).y).toBeCloseTo((MAX_RAISE - raise) * c, 6);
          });
          for (const place of places) {
            const card: Rect = {
              x: place.x,
              y: place.y,
              width: c,
              height: M.cardHeight * c,
            };
            expect(within(card, { x: 0, y: 0, ...box })).toBe(true);
          }
        }
      }
    });

    test("each has a label centred under its card, on one line trickLabelGap below the cards that are not raised, the height of trickLabelHeight, inside the box", () => {
      // The cards that are not raised are the lowest, at max(trickRowRaise).
      const line = (MAX_RAISE + M.cardHeight + M.trickLabelGap) * 1;
      for (const c of sizes) {
        for (const room of rowBoxes(c)) {
          const box = trickBoxSize("row", c, room);
          for (const played of sequences()) {
            const places = placeTrick("row", c, box, played, zero);
            for (const place of places) {
              const label = place.label;
              expect(label).toBeDefined();
              if (!label) continue;
              expect(label.y).toBeCloseTo(line * c, 6);
              expect(label.height).toBeCloseTo(M.trickLabelHeight * c, 6);
              expect(label.x + label.width / 2).toBeCloseTo(place.x + c / 2, 6);
              expect(within(label, { x: 0, y: 0, ...box })).toBe(true);
            }
          }
        }
      }
    });

    test("a label is as wide as the distance between cards, so labels never overlap", () => {
      const bad: string[] = [];
      for (const c of sizes) {
        for (const room of rowBoxes(c)) {
          const box = trickBoxSize("row", c, room);
          const step = (box.width - c) / 3;
          for (const played of sequences()) {
            const places = placeTrick("row", c, box, played, zero);
            places.forEach((place) => {
              const label = place.label;
              if (!label) {
                bad.push("no label");
              } else if (!near(label.width, step)) {
                bad.push(`${String(c)} ${String(room)}`);
              }
            });
            for (let i = 0; i < places.length; i++) {
              for (let j = i + 1; j < places.length; j++) {
                const a = at(places, i).label;
                const b = at(places, j).label;
                if (a && b && overlap(a, b))
                  bad.push(`overlap ${String(i)} ${String(j)}`);
              }
            }
          }
        }
      }
      expect(bad.slice(0, 5)).toEqual([]);
    });

    test("no label lies over any card of the row, at the tightest and loosest box and between", () => {
      const bad: string[] = [];
      for (const c of sizes) {
        for (const room of rowBoxes(c)) {
          const box = trickBoxSize("row", c, room);
          for (const played of sequences()) {
            const places = placeTrick("row", c, box, played, zero);
            for (const [i, owner] of places.entries()) {
              const label = owner.label;
              if (!label) continue;
              for (const [j, card] of places.entries()) {
                const rect: Rect = {
                  x: card.x,
                  y: card.y,
                  width: c,
                  height: M.cardHeight * c,
                };
                if (overlap(label, rect)) {
                  bad.push(`label ${String(i)} over card ${String(j)}`);
                }
              }
            }
          }
        }
      }
      expect(bad.slice(0, 5)).toEqual([]);
    });

    test("the row ignores jitter", () => {
      const c = 70;
      const box = trickBoxSize("row", c, 1000);
      expect(
        placeTrick("row", c, box, POSITIONS, {
          top: 0.05,
          bottom: -0.05,
          left: 0.03,
          right: -0.02,
        }),
      ).toEqual(placeTrick("row", c, box, POSITIONS, zero));
    });
  });
});
