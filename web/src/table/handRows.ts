// Which cards of a hand share a row. `docs/table-layout.md` is the
// specification.

/** The suits in the order that settles ties. */
export const SUITS = ["spades", "hearts", "clubs", "diamonds"] as const;

export type HandSuit = (typeof SUITS)[number];

/** How many cards of each suit a hand holds. */
export type SuitCounts = Readonly<Record<HandSuit, number>>;

/**
 * A run of one suit's cards within a row. The cards of a suit are numbered
 * from 0 in ascending rank; the run is `count` of them from `start`.
 */
export interface Segment {
  suit: HandSuit;
  start: number;
  count: number;
}

export interface HandRows {
  top: Segment[];
  /** Empty when the hand holds fewer than two cards. */
  bottom: Segment[];
}

/** Rows of whole suits are acceptable when they differ by no more than this. */
const WHOLE_SUIT_BALANCE = 2;
/** A split suit must leave the rows differing by no more than this. */
const SPLIT_SUIT_BALANCE = 1;

function isRed(suit: HandSuit): boolean {
  return suit === "hearts" || suit === "diamonds";
}

function size(row: readonly Segment[]): number {
  return row.reduce((sum, segment) => sum + segment.count, 0);
}

function sameColourNeighbours(row: readonly Segment[]): number {
  let count = 0;
  for (let i = 1; i < row.length; i++) {
    const before = row[i - 1];
    const after = row[i];
    if (before && after && isRed(before.suit) === isRed(after.suit)) count++;
  }
  return count;
}

function suitIndexes(row: readonly Segment[]): number[] {
  return row.map((segment) => SUITS.indexOf(segment.suit));
}

/** Compares two lists of numbers item by item; a shorter prefix comes first. */
function compareLists(a: readonly number[], b: readonly number[]): number {
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    const difference = (a[i] ?? 0) - (b[i] ?? 0);
    if (difference !== 0) return difference;
  }
  return a.length - b.length;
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

/** Orders the segments of one row. */
function arrange(row: readonly Segment[]): Segment[] {
  let best: Segment[] | undefined;
  for (const candidate of permutations(row)) {
    if (
      !best ||
      compareLists(
        [sameColourNeighbours(candidate), ...suitIndexes(candidate)],
        [sameColourNeighbours(best), ...suitIndexes(best)],
      ) < 0
    ) {
      best = candidate;
    }
  }
  return best ?? [];
}

function wholeSuits(counts: SuitCounts): Segment[] {
  return SUITS.filter((suit) => counts[suit] > 0).map((suit) => ({
    suit,
    start: 0,
    count: counts[suit],
  }));
}

/** The order of a hand shown in a single row. */
export function oneRow(counts: SuitCounts): Segment[] {
  return arrange(wholeSuits(counts));
}

interface Candidate {
  rows: HandRows;
  /** Lower is better, compared item by item. */
  score: number[];
}

/** Arranges two rows, decides which is on top, and scores the result. */
function candidate(a: readonly Segment[], b: readonly Segment[]): Candidate {
  const first = arrange(a);
  const second = arrange(b);
  const firstKey = [-size(first), ...suitIndexes(first), first[0]?.start ?? 0];
  const secondKey = [
    -size(second),
    ...suitIndexes(second),
    second[0]?.start ?? 0,
  ];
  const [top, bottom] =
    compareLists(firstKey, secondKey) <= 0 ? [first, second] : [second, first];
  const topSuits = suitIndexes(top);
  const bottomSuits = suitIndexes(bottom);
  return {
    rows: { top, bottom },
    score: [
      sameColourNeighbours(top) + sameColourNeighbours(bottom),
      size(top) - size(bottom),
      topSuits[0] ?? 0,
      bottomSuits[0] ?? 0,
      // The lower cards of a suit that is cut belong in the top row.
      top.some((segment) => segment.start > 0) ? 1 : 0,
      ...topSuits,
      ...bottomSuits,
    ],
  };
}

function best(candidates: readonly Candidate[]): HandRows | undefined {
  let winner: Candidate | undefined;
  for (const each of candidates) {
    if (!winner || compareLists(each.score, winner.score) < 0) winner = each;
  }
  return winner?.rows;
}

function unevenness(rows: HandRows): number {
  return size(rows.top) - size(rows.bottom);
}

/** Every way to deal `segments` into two rows, each row seen once as `a`. */
function dealings(segments: readonly Segment[]): [Segment[], Segment[]][] {
  const result: [Segment[], Segment[]][] = [];
  for (let mask = 0; mask < 1 << segments.length; mask++) {
    result.push([
      segments.filter((_, i) => (mask & (1 << i)) !== 0),
      segments.filter((_, i) => (mask & (1 << i)) === 0),
    ]);
  }
  return result;
}

/**
 * Chooses the two rows of a hand too wide for one. The result depends only
 * on how many cards of each suit are held.
 */
export function splitHand(counts: SuitCounts): HandRows {
  const suits = wholeSuits(counts);
  const total = size(suits);
  if (total < 2) return { top: arrange(suits), bottom: [] };

  const whole = dealings(suits)
    .filter(([a, b]) => a.length > 0 && b.length > 0)
    .map(([a, b]) => candidate(a, b))
    .filter((each) => unevenness(each.rows) <= WHOLE_SUIT_BALANCE);
  const wholeChoice = best(whole);
  if (wholeChoice) return wholeChoice;

  // No pairing of whole suits is even enough, so the largest suit is cut in
  // two. Its lower cards go to one row and the rest to the other.
  let largest = suits[0];
  for (const suit of suits) {
    if (largest && suit.count > largest.count) largest = suit;
  }
  if (!largest) return { top: [], bottom: [] };
  const cut = largest;
  const others = suits.filter((segment) => segment !== cut);

  const split: Candidate[] = [];
  for (let kept = 1; kept < cut.count; kept++) {
    const lower = { suit: cut.suit, start: 0, count: kept };
    const upper = { suit: cut.suit, start: kept, count: cut.count - kept };
    for (const [a, b] of dealings(others)) {
      split.push(candidate([...a, lower], [...b, upper]));
    }
  }
  const even = split.filter(
    (each) => unevenness(each.rows) <= SPLIT_SUIT_BALANCE,
  );
  return (
    best(even.length > 0 ? even : split) ?? { top: arrange(suits), bottom: [] }
  );
}
