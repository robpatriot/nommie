// Only what would make the game unplayable is tested: a card with no place,
// something out of reach, or one thing over another. Whether a layout looks
// right is judged by eye.
import { describe, expect, test } from "vitest";
import {
  METRICS,
  POSITIONS,
  layoutTable,
  placeTrick,
  type HandRowCounts,
  type Position,
  type Rect,
  type TableLayout,
} from "./layout";

const TOL = 1e-6;

const right = (r: Rect): number => r.x + r.width;
const bottomOf = (r: Rect): number => r.y + r.height;

const overlap = (a: Rect, b: Rect): boolean =>
  a.x < right(b) - TOL &&
  b.x < right(a) - TOL &&
  a.y < bottomOf(b) - TOL &&
  b.y < bottomOf(a) - TOL;

const within = (inner: Rect, outer: Rect): boolean =>
  inner.x >= outer.x - TOL &&
  inner.y >= outer.y - TOL &&
  right(inner) <= right(outer) + TOL &&
  bottomOf(inner) <= bottomOf(outer) + TOL;

interface Case {
  width: number;
  height: number;
  hand: HandRowCounts | null;
  layout: TableLayout;
}

/** Someone watching, and hands whole and part played, in one row and two. */
const HANDS: readonly (HandRowCounts | null)[] = [
  null,
  { top: 0, bottom: 0 },
  { top: 1, bottom: 0 },
  { top: 13, bottom: 0 },
  { top: 7, bottom: 6 },
  { top: 1, bottom: 6 },
  { top: 0, bottom: 6 },
];

const CASES: readonly Case[] = HANDS.flatMap((hand) => {
  const cases: Case[] = [];
  for (let width = 150; width <= 1600; width += 50) {
    for (let height = 150; height <= 1600; height += 50) {
      const layout = layoutTable({ width, height, hand });
      cases.push({ width, height, hand, layout });
    }
  }
  return cases;
});

/** Runs a check over every case, and reports the first that fail. */
function forEveryCase(
  check: (each: Case, fail: (what: string) => void) => void,
) {
  const bad: string[] = [];
  for (const each of CASES) {
    check(each, (what) => {
      bad.push(
        `${what} @ ${String(each.width)}x${String(each.height)} hand=${JSON.stringify(each.hand)}`,
      );
    });
  }
  expect(bad.slice(0, 5)).toEqual([]);
}

/** The cards and labels of a full trick, on the table, at one jitter. */
function trickAt(layout: TableLayout, jitter: number) {
  const { cardWidth, cardHeight, trick, trickBox: box } = layout;
  const each = Object.fromEntries(POSITIONS.map((p) => [p, jitter])) as Record<
    Position,
    number
  >;
  const places = placeTrick(trick, cardWidth, box, POSITIONS, each);
  const onTable = (r: Rect): Rect => ({ ...r, x: box.x + r.x, y: box.y + r.y });
  return {
    cards: places.map(({ x, y }) =>
      onTable({ x, y, width: cardWidth, height: cardHeight }),
    ),
    labels: places.flatMap(({ label }) => (label ? [onTable(label)] : [])),
  };
}

describe("layoutTable", () => {
  test("a hand has a place of its own for each of its cards, and someone watching has none", () => {
    forEveryCase(({ hand, layout }, fail) => {
      const cards = layout.hand?.cards ?? null;
      const count = cards?.length ?? null;
      if (count !== (hand ? hand.top + hand.bottom : null)) fail(String(count));
      // Cards lie over one another, but each leaves some of the last in sight.
      cards?.forEach((card, i) => {
        const last = cards[i - 1];
        if (last?.y === card.y && card.x - last.x < 1) fail("card hidden");
      });
    });
  });

  test("everything is inside the table's area, which fits the space when the layout says so", () => {
    forEveryCase(({ width, height, layout }, fail) => {
      const whole: Rect = { x: 0, y: 0, ...layout.size };
      if (layout.fits && !within(whole, { x: 0, y: 0, width, height })) {
        fail("table over the space");
      }
      const things: [string, Rect][] = [
        ...POSITIONS.map((p): [string, Rect] => [p, layout.seats[p]]),
        ["trick area", layout.trickArea],
        ["bids", layout.pills.bids],
        ["trump", layout.pills.trump],
      ];
      if (layout.hand) {
        const { panel, area, strip } = layout.hand;
        things.push(["hand panel", panel], ["hand", area], ["strip", strip]);
      }
      for (const [what, rect] of things) {
        if (!within(rect, whole)) fail(what);
      }
    });
  });

  // With the next test, this keeps the cards themselves off everything else.
  test("the cards and labels lie within the trick's area and the hand's", () => {
    forEveryCase(({ layout }, fail) => {
      for (const jitter of [-METRICS.trickJitter, METRICS.trickJitter]) {
        const { cards, labels } = trickAt(layout, jitter);
        for (const each of [...cards, ...labels]) {
          if (!within(each, layout.trickArea)) fail("trick");
        }
      }
      if (!layout.hand) return;
      const { cardWidth: width, cardHeight: height } = layout;
      for (const { x, y } of layout.hand.cards) {
        if (!within({ x, y, width, height }, layout.hand.area)) fail("hand");
      }
    });
  });

  test("the seats, the trick and the hand do not overlap", () => {
    forEveryCase(({ layout }, fail) => {
      const areas: [string, Rect][] = [
        ...POSITIONS.map((p): [string, Rect] => [p, layout.seats[p]]),
        ["trick", layout.trickArea],
      ];
      if (layout.hand) {
        areas.push(["hand", layout.hand.area], ["strip", layout.hand.strip]);
      }
      areas.forEach(([a, first], i) => {
        for (const [b, second] of areas.slice(i + 1)) {
          if (overlap(first, second)) fail(`${a} over ${b}`);
        }
      });
    });
  });

  test("the bids and the trump cover no card or label of the trick", () => {
    forEveryCase(({ layout }, fail) => {
      for (const jitter of [-METRICS.trickJitter, METRICS.trickJitter]) {
        const { cards, labels } = trickAt(layout, jitter);
        for (const pill of [layout.pills.bids, layout.pills.trump]) {
          if ([...cards, ...labels].some((each) => overlap(each, pill))) {
            fail(`${layout.trick} ${layout.pills.place}`);
          }
        }
      }
    });
  });
});
