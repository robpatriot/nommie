import { describe, expect, test } from "vitest";
import {
  SUITS,
  oneRow,
  splitHand,
  type HandSuit,
  type Segment,
  type SuitCounts,
} from "./handRows";

const MAX_CARDS = 13;

function counts(
  spades: number,
  hearts: number,
  clubs: number,
  diamonds: number,
): SuitCounts {
  return { spades, hearts, clubs, diamonds };
}

/** Every way of holding up to MAX_CARDS cards across the four suits. */
function allHands(): SuitCounts[] {
  const result: SuitCounts[] = [];
  for (let s = 0; s <= MAX_CARDS; s++) {
    for (let h = 0; s + h <= MAX_CARDS; h++) {
      for (let c = 0; s + h + c <= MAX_CARDS; c++) {
        for (let d = 0; s + h + c + d <= MAX_CARDS; d++) {
          result.push(counts(s, h, c, d));
        }
      }
    }
  }
  return result;
}

const index = (suit: HandSuit): number => SUITS.indexOf(suit);
const isRed = (suit: HandSuit): boolean =>
  suit === "hearts" || suit === "diamonds";
const total = (c: SuitCounts): number =>
  c.spades + c.hearts + c.clubs + c.diamonds;
const size = (row: readonly Segment[]): number =>
  row.reduce((sum, segment) => sum + segment.count, 0);
const held = (c: SuitCounts): HandSuit[] => SUITS.filter((suit) => c[suit] > 0);

function seg(suit: HandSuit, count: number, start = 0): Segment {
  return { suit, start, count };
}

function neighbours(order: readonly HandSuit[]): number {
  let n = 0;
  for (let i = 1; i < order.length; i++) {
    const before = order[i - 1];
    const after = order[i];
    if (
      before !== undefined &&
      after !== undefined &&
      isRed(before) === isRed(after)
    )
      n++;
  }
  return n;
}

function permutations<T>(items: readonly T[]): T[][] {
  if (items.length <= 1) return [[...items]];
  return items.flatMap((item, i) =>
    permutations([...items.slice(0, i), ...items.slice(i + 1)]).map((rest) => [
      item,
      ...rest,
    ]),
  );
}

function lessList(a: readonly number[], b: readonly number[]): boolean {
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    const x = a[i] ?? 0;
    const y = b[i] ?? 0;
    if (x !== y) return x < y;
  }
  return a.length < b.length;
}

/** The order of one row, from the specification: fewest same-colour
 * neighbours, then the fixed order of suits. */
function bestOrder(suits: readonly HandSuit[]): HandSuit[] {
  let best: HandSuit[] | undefined;
  let bestKey: number[] = [];
  for (const order of permutations(suits)) {
    const key = [neighbours(order), ...order.map(index)];
    if (!best || lessList(key, bestKey)) {
      best = order;
      bestKey = key;
    }
  }
  return best ?? [];
}

const suitsOf = (row: readonly Segment[]): HandSuit[] =>
  row.map((segment) => segment.suit);

interface Candidate {
  a: readonly Segment[];
  b: readonly Segment[];
}

function firstSuit(row: readonly Segment[]): number {
  const head = bestOrder(suitsOf(row))[0];
  return head === undefined ? -1 : index(head);
}

/** What rule 4 compares, for rows already in place: neighbours, evenness,
 * the first suit of each row, and whether the lowest cards of a cut suit are
 * in the top row (0) or not (1). */
function scoreRows(
  top: readonly Segment[],
  bottom: readonly Segment[],
): number[] {
  const cut = top.find((segment) =>
    bottom.some((other) => other.suit === segment.suit),
  );
  return [
    neighbours(bestOrder(suitsOf(top))) +
      neighbours(bestOrder(suitsOf(bottom))),
    size(top) - size(bottom),
    firstSuit(top),
    firstSuit(bottom),
    cut && cut.start !== 0 ? 1 : 0,
  ];
}

/** The best score of two rows, with them put the way rule 5 allows. */
function scoreOf(a: readonly Segment[], b: readonly Segment[]): number[] {
  const topFirst = (x: readonly Segment[], y: readonly Segment[]): boolean =>
    size(x) > size(y) || (size(x) === size(y) && firstSuit(x) <= firstSuit(y));
  const scores: number[][] = [];
  if (topFirst(a, b)) scores.push(scoreRows(a, b));
  if (topFirst(b, a)) scores.push(scoreRows(b, a));
  let winner: number[] | undefined;
  for (const score of scores) {
    if (!winner || lessList(score, winner)) winner = score;
  }
  return winner ?? [];
}

function best(
  candidates: readonly Candidate[],
  limit: number,
): number[] | undefined {
  let winner: number[] | undefined;
  for (const { a, b } of candidates) {
    if (Math.abs(size(a) - size(b)) > limit) continue;
    const score = scoreOf(a, b);
    if (!winner || lessList(score, winner)) winner = score;
  }
  return winner;
}

/** Every sharing of whole suits between two rows that are not empty. */
function wholeSharings(c: SuitCounts): Candidate[] {
  const suits = held(c).map((suit) => seg(suit, c[suit]));
  const result: Candidate[] = [];
  for (let mask = 1; mask < (1 << suits.length) - 1; mask++) {
    result.push({
      a: suits.filter((_, i) => (mask & (1 << i)) !== 0),
      b: suits.filter((_, i) => (mask & (1 << i)) === 0),
    });
  }
  return result;
}

function largestSuit(c: SuitCounts): HandSuit {
  let largest: HandSuit | undefined;
  for (const suit of held(c)) {
    if (largest === undefined || c[suit] > c[largest]) largest = suit;
  }
  if (largest === undefined) throw new Error("no cards");
  return largest;
}

/** Every way of cutting the largest suit, with the others dealt either way. */
function cutSharings(c: SuitCounts): Candidate[] {
  const cut = largestSuit(c);
  const others = held(c)
    .filter((suit) => suit !== cut)
    .map((suit) => seg(suit, c[suit]));
  const result: Candidate[] = [];
  for (let kept = 1; kept < c[cut]; kept++) {
    for (let mask = 0; mask < 1 << others.length; mask++) {
      result.push({
        a: [
          seg(cut, kept),
          ...others.filter((_, i) => (mask & (1 << i)) !== 0),
        ],
        b: [
          seg(cut, c[cut] - kept, kept),
          ...others.filter((_, i) => (mask & (1 << i)) === 0),
        ],
      });
    }
  }
  return result;
}

function cards(row: readonly Segment[]): string[] {
  return row.flatMap((segment) =>
    Array.from(
      { length: segment.count },
      (_, i) => `${segment.suit}${String(segment.start + i)}`,
    ),
  );
}

function everyCard(c: SuitCounts): string[] {
  return SUITS.flatMap((suit) =>
    Array.from({ length: c[suit] }, (_, i) => `${suit}${String(i)}`),
  );
}

function describeHand(c: SuitCounts): string {
  return JSON.stringify(c);
}

describe("oneRow", () => {
  test("all four suits: spades, hearts, clubs, diamonds", () => {
    expect(oneRow(counts(5, 3, 2, 4))).toEqual([
      seg("spades", 5),
      seg("hearts", 3),
      seg("clubs", 2),
      seg("diamonds", 4),
    ]);
  });

  test("no hearts: spades, diamonds, clubs", () => {
    expect(oneRow(counts(2, 0, 6, 1))).toEqual([
      seg("spades", 2),
      seg("diamonds", 1),
      seg("clubs", 6),
    ]);
  });

  test("no clubs: hearts, spades, diamonds", () => {
    expect(oneRow(counts(4, 2, 0, 3))).toEqual([
      seg("hearts", 2),
      seg("spades", 4),
      seg("diamonds", 3),
    ]);
  });

  test("spades and clubs only: spades, clubs", () => {
    expect(oneRow(counts(3, 0, 7, 0))).toEqual([
      seg("spades", 3),
      seg("clubs", 7),
    ]);
  });

  test("an empty hand has no segments", () => {
    expect(oneRow(counts(0, 0, 0, 0))).toEqual([]);
  });

  test("a single suit is one segment of all its cards", () => {
    for (const suit of SUITS) {
      expect(oneRow({ ...counts(0, 0, 0, 0), [suit]: 9 })).toEqual([
        seg(suit, 9),
      ]);
    }
  });

  test("every hand: held suits once each, whole, from card 0, in the fewest-same-colour order, ties in the fixed order", () => {
    const bad: string[] = [];
    for (const c of allHands()) {
      const expected = bestOrder(held(c)).map((suit) => seg(suit, c[suit]));
      const actual = oneRow(c);
      if (JSON.stringify(actual) !== JSON.stringify(expected)) {
        bad.push(describeHand(c));
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });
});

describe("splitHand", () => {
  test("a hand of fewer than two cards has one row", () => {
    expect(splitHand(counts(0, 0, 0, 0))).toEqual({ top: [], bottom: [] });
    for (const suit of SUITS) {
      expect(splitHand({ ...counts(0, 0, 0, 0), [suit]: 1 })).toEqual({
        top: [seg(suit, 1)],
        bottom: [],
      });
    }
  });

  test("suits are kept whole when they can be: seven spades and six diamonds", () => {
    expect(splitHand(counts(7, 0, 0, 6))).toEqual({
      top: [seg("spades", 7)],
      bottom: [seg("diamonds", 6)],
    });
  });

  test("two rows of equal length: the top starts with the earlier suit", () => {
    expect(splitHand(counts(3, 3, 0, 0))).toEqual({
      top: [seg("spades", 3)],
      bottom: [seg("hearts", 3)],
    });
  });

  test("two of each suit: fewest same-colour neighbours, then the earliest suit on top", () => {
    expect(splitHand(counts(2, 2, 2, 2))).toEqual({
      top: [seg("spades", 2), seg("diamonds", 2)],
      bottom: [seg("hearts", 2), seg("clubs", 2)],
    });
  });

  test("one of each suit splits two and two", () => {
    expect(splitHand(counts(1, 1, 1, 1))).toEqual({
      top: [seg("spades", 1), seg("diamonds", 1)],
      bottom: [seg("hearts", 1), seg("clubs", 1)],
    });
  });

  test("thirteen of one suit is cut into seven and six, the lowest cards in the top row", () => {
    expect(splitHand(counts(13, 0, 0, 0))).toEqual({
      top: [seg("spades", 7)],
      bottom: [seg("spades", 6, 7)],
    });
  });

  test("two equal rows of a cut suit: the lowest cards are in the top row", () => {
    expect(splitHand(counts(0, 0, 4, 0))).toEqual({
      top: [seg("clubs", 2)],
      bottom: [seg("clubs", 2, 2)],
    });
  });

  test("every card is in exactly one row, and at most one suit is in both", () => {
    const bad: string[] = [];
    for (const c of allHands()) {
      const { top, bottom } = splitHand(c);
      const all = [...cards(top), ...cards(bottom)];
      if (
        JSON.stringify([...all].sort()) !== JSON.stringify(everyCard(c).sort())
      ) {
        bad.push(`${describeHand(c)}: cards`);
      }
      const both = SUITS.filter(
        (suit) =>
          top.some((segment) => segment.suit === suit) &&
          bottom.some((segment) => segment.suit === suit),
      );
      if (both.length > 1)
        bad.push(`${describeHand(c)}: ${both.join(",")} in both`);
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("a suit in both rows is cut once: the lowest cards in one row, the rest in the other", () => {
    const bad: string[] = [];
    for (const c of allHands()) {
      const { top, bottom } = splitHand(c);
      for (const suit of SUITS) {
        const inTop = top.filter((segment) => segment.suit === suit);
        const inBottom = bottom.filter((segment) => segment.suit === suit);
        if (inTop.length === 0 || inBottom.length === 0) continue;
        const mine = [...inTop, ...inBottom];
        const lowest = mine.find((segment) => segment.start === 0);
        const rest = mine.find((segment) => segment.start !== 0);
        if (
          inTop.length !== 1 ||
          inBottom.length !== 1 ||
          !lowest ||
          !rest ||
          rest.start !== lowest.count
        ) {
          bad.push(describeHand(c));
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("each row is ordered as a single row is", () => {
    const bad: string[] = [];
    for (const c of allHands()) {
      const rows = splitHand(c);
      for (const row of [rows.top, rows.bottom]) {
        const suits = suitsOf(row);
        if (new Set(suits).size !== suits.length) {
          bad.push(`${describeHand(c)}: repeated suit`);
        } else if (JSON.stringify(suits) !== JSON.stringify(bestOrder(suits))) {
          bad.push(`${describeHand(c)}: ${suits.join(",")}`);
        }
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("the longer row is the top; of equal rows the top starts with the earlier suit", () => {
    const bad: string[] = [];
    for (const c of allHands()) {
      if (total(c) < 2) continue;
      const { top, bottom } = splitHand(c);
      const topFirst = top[0] ? index(top[0].suit) : -1;
      const bottomFirst = bottom[0] ? index(bottom[0].suit) : -1;
      const ok =
        size(top) > size(bottom) ||
        (size(top) === size(bottom) && topFirst <= bottomFirst);
      if (!ok) bad.push(describeHand(c));
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("a hand of one suit is cut in half, the odd card in the top row", () => {
    for (const suit of SUITS) {
      for (let n = 2; n <= MAX_CARDS; n++) {
        const { top, bottom } = splitHand({ ...counts(0, 0, 0, 0), [suit]: n });
        const high = Math.ceil(n / 2);
        expect({ top, bottom }).toEqual({
          top: [seg(suit, high)],
          bottom: [seg(suit, n - high, high)],
        });
      }
    }
  });

  test("a hand of two or more cards has two rows", () => {
    const bad: string[] = [];
    for (const c of allHands()) {
      if (total(c) < 2) continue;
      const { top, bottom } = splitHand(c);
      if (size(top) === 0 || size(bottom) === 0) bad.push(describeHand(c));
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("suits are kept whole if some sharing leaves the rows within two cards; the best such sharing is used", () => {
    const bad: string[] = [];
    for (const c of allHands()) {
      if (total(c) < 2) continue;
      const expected = best(wholeSharings(c), 2);
      if (!expected) continue;
      const { top, bottom } = splitHand(c);
      const topSuits = suitsOf(top);
      const bottomSuits = suitsOf(bottom);
      if (topSuits.some((suit) => bottomSuits.includes(suit))) {
        bad.push(`${describeHand(c)}: a suit was cut`);
        continue;
      }
      const actual = scoreRows(top, bottom);
      if (JSON.stringify(actual) !== JSON.stringify(expected)) {
        bad.push(
          `${describeHand(c)}: ${JSON.stringify(actual)} not ${JSON.stringify(expected)}`,
        );
      }
    }
    expect(bad.slice(0, 5)).toEqual([]);
  });

  test("otherwise the largest suit (the first of equals) is cut, the rows differ by at most one, and the best such way is used", () => {
    const bad: string[] = [];
    let checked = 0;
    for (const c of allHands()) {
      if (total(c) < 2) continue;
      if (best(wholeSharings(c), 2)) continue;
      const expected = best(cutSharings(c), 1);
      if (!expected) {
        bad.push(`${describeHand(c)}: no even cut exists`);
        continue;
      }
      checked++;
      const { top, bottom } = splitHand(c);
      const cut = largestSuit(c);
      const inBoth = SUITS.filter(
        (suit) => suitsOf(top).includes(suit) && suitsOf(bottom).includes(suit),
      );
      if (inBoth.length !== 1 || inBoth[0] !== cut) {
        bad.push(`${describeHand(c)}: cut ${inBoth.join(",")}, wanted ${cut}`);
        continue;
      }
      if (Math.abs(size(top) - size(bottom)) > 1) {
        bad.push(
          `${describeHand(c)}: rows ${String(size(top))}/${String(size(bottom))}`,
        );
        continue;
      }
      const actual = scoreRows(top, bottom);
      if (JSON.stringify(actual) !== JSON.stringify(expected)) {
        bad.push(
          `${describeHand(c)}: ${JSON.stringify(actual)} not ${JSON.stringify(expected)}`,
        );
      }
    }
    expect(checked).toBeGreaterThan(0);
    expect(bad.slice(0, 5)).toEqual([]);
  });
});
