// Where everything on the table goes. `docs/table-layout.md` is the
// specification.
//
// Nothing here measures the screen: the same space and hand always give the
// same layout, and a layout is never fed back in.

/** Where a seat is, as its viewer sees the table. Play passes clockwise:
 * bottom, left, top, right. */
export type Position = "bottom" | "left" | "top" | "right";

/** The positions in the order of play, starting from the viewer. */
export const POSITIONS = ["bottom", "left", "top", "right"] as const;

export type TableArrangement = "cross" | "stacked";
export type TrickArrangement = "cross" | "row";

export interface Size {
  width: number;
  height: number;
}

export interface Rect extends Size {
  x: number;
  y: number;
}

/** Where one card goes. A card with a higher `z` lies over one with a lower. */
export interface CardPlace {
  x: number;
  y: number;
  z: number;
}

export interface TrickCardPlace extends CardPlace {
  /** Where the player's name goes. Only the row has labels. */
  label?: Rect;
}

/**
 * Every size on the table. The card's width is in pixels; everything else is
 * a multiple of the card's width, so the table keeps its proportions at any
 * size.
 */
export const METRICS = {
  cardWidthMin: 52,
  cardWidthMax: 88,
  cardHeight: 1.4,

  gap: 0.15,
  seatWidth: 1.8,
  /** A seat in the stacked table fills its cell up to this. */
  seatWidthMax: 3,
  seatHeight: 0.8,

  /** The least of a covered card that stays in view in the hand. */
  handStepMin: 0.32,
  /** The distance between the cards of a hand with room to spare. */
  handStepMax: 0.9,
  /** How far below the top row the bottom row starts. */
  handRowOffset: 0.84,

  /** The space between the trick area's edge and its cards. */
  trickPadding: 0.2,
  /** How far a card of the cross lies from the centre, towards its seat. */
  trickCrossX: 0.42,
  trickCrossY: 0.38,
  /** The furthest a card of the cross is moved to keep edges apart. */
  trickJitter: 0.06,
  /** The distance between the cards of the row, at its tightest and loosest. */
  trickRowStepMin: 0.6,
  trickRowStepMax: 1.05,
  /** How far the second and fourth cards of the row are raised. */
  trickRowRaise: [0, 0.14, 0, 0.168],
  trickLabelGap: 0.08,
  trickLabelHeight: 0.35,
} as const;

const TRICK_ROW_RAISE_MAX = Math.max(...METRICS.trickRowRaise);

/** The widths of the row's cards, tightest and loosest. */
const TRICK_ROW_WIDTH_MIN = 1 + 3 * METRICS.trickRowStepMin;
const TRICK_ROW_WIDTH_MAX = 1 + 3 * METRICS.trickRowStepMax;

/**
 * The box a trick's cards are placed in. The cross's box has room for every
 * card moved its furthest, so its size never depends on the trick shown. The
 * row's box is as wide as `maxWidth` allows, between its tightest and its
 * loosest.
 */
export function trickBoxSize(
  arrangement: TrickArrangement,
  cardWidth: number,
  maxWidth = Infinity,
): Size {
  const m = METRICS;
  if (arrangement === "cross") {
    return {
      width: cardWidth * (1 + 2 * m.trickCrossX + 2 * m.trickJitter),
      height:
        cardWidth * (m.cardHeight + 2 * m.trickCrossY + 2 * m.trickJitter),
    };
  }
  return {
    width:
      cardWidth *
      Math.min(
        Math.max(maxWidth / cardWidth, TRICK_ROW_WIDTH_MIN),
        TRICK_ROW_WIDTH_MAX,
      ),
    height:
      cardWidth *
      (TRICK_ROW_RAISE_MAX +
        m.cardHeight +
        m.trickLabelGap +
        m.trickLabelHeight),
  };
}

/**
 * Places a trick's cards within its box, from the box's top left corner.
 * `played` is the position of whoever played each card, in the order played.
 * The cards come back in that order, each lying over the ones before it, so
 * the last card played is the one in full view.
 *
 * `jitter` moves the cards of the cross, by fractions of the card's width
 * no greater than `METRICS.trickJitter`. The row ignores it.
 */
export function placeTrick(
  arrangement: TrickArrangement,
  cardWidth: number,
  box: Size,
  played: readonly Position[],
  jitter?: Readonly<Record<Position, number>>,
): TrickCardPlace[] {
  const m = METRICS;
  const cardHeight = cardWidth * m.cardHeight;

  if (arrangement === "cross") {
    const left = (box.width - cardWidth) / 2;
    const top = (box.height - cardHeight) / 2;
    return played.map((position, z) => {
      const moved = (jitter?.[position] ?? 0) * cardWidth;
      switch (position) {
        case "top":
          return { x: left + moved, y: top - m.trickCrossY * cardWidth, z };
        case "bottom":
          return { x: left + moved, y: top + m.trickCrossY * cardWidth, z };
        case "left":
          return { x: left - m.trickCrossX * cardWidth, y: top + moved, z };
        case "right":
          return { x: left + m.trickCrossX * cardWidth, y: top + moved, z };
      }
    });
  }

  const step = (box.width - cardWidth) / 3;
  return played.map((_, z) => {
    const x = z * step;
    const y = (TRICK_ROW_RAISE_MAX - (m.trickRowRaise[z] ?? 0)) * cardWidth;
    // A label is as wide as the part of its card that stays in view, so the
    // names never run into each other.
    const labelWidth = z === played.length - 1 ? cardWidth : step;
    return {
      x,
      y,
      z,
      label: {
        x,
        // Every label is on one line, below the cards that are not raised:
        // under its own raised card it would lie over the card beside it.
        y: (TRICK_ROW_RAISE_MAX + m.cardHeight + m.trickLabelGap) * cardWidth,
        width: Math.min(labelWidth, cardWidth),
        height: m.trickLabelHeight * cardWidth,
      },
    };
  });
}

/** How many cards are in each row of the hand as it would be split. */
export interface HandRowCounts {
  top: number;
  /** 0 when the hand cannot be split. */
  bottom: number;
}

export interface TableSpace {
  width: number;
  height: number;
  /**
   * The viewer's hand, or null for someone watching, who has none. An empty
   * hand keeps its place on the table.
   */
  hand: HandRowCounts | null;
}

export interface HandLayout {
  area: Rect;
  rows: 1 | 2;
  /**
   * One place for each card: the top row from left to right, then the
   * bottom row. In one row, every card of the hand is in it.
   */
  cards: CardPlace[];
}

export interface TableLayout {
  cardWidth: number;
  cardHeight: number;
  table: TableArrangement;
  trick: TrickArrangement;
  /** False when the table is too big for its space even at its smallest. */
  fits: boolean;
  /** The space the table takes, from the top left corner of its space. */
  size: Size;
  seats: Record<Position, Rect>;
  /** The whole trick area, and within it the box the cards are placed in. */
  trickArea: Rect;
  trickBox: Rect;
  /** Null for someone watching. */
  hand: HandLayout | null;
}

interface Combination {
  table: TableArrangement;
  trick: TrickArrangement;
  handRows: 0 | 1 | 2;
}

function longestRow(combination: Combination, hand: HandRowCounts): number {
  return combination.handRows === 2
    ? Math.max(hand.top, hand.bottom)
    : hand.top + hand.bottom;
}

function handHeight(combination: Combination): number {
  const m = METRICS;
  if (combination.handRows === 0) return 0;
  return (
    m.gap + m.cardHeight + (combination.handRows === 2 ? m.handRowOffset : 0)
  );
}

function trickAreaHeight(trick: TrickArrangement): number {
  return trickBoxSize(trick, 1).height + 2 * METRICS.trickPadding;
}

/** What a combination needs, in card widths. */
function needs(combination: Combination, hand: HandRowCounts | null): Size {
  const m = METRICS;
  const trickWidth =
    trickBoxSize(combination.trick, 1, 0).width + 2 * m.trickPadding;
  const handWidth = hand
    ? 1 + Math.max(longestRow(combination, hand) - 1, 0) * m.handStepMin
    : 0;
  const tableWidth =
    combination.table === "cross"
      ? 2 * m.seatWidth + 2 * m.gap + trickWidth
      : Math.max(2 * m.seatWidth + m.gap, trickWidth);
  return {
    width: Math.max(tableWidth, handWidth),
    // Both tables are the same height: two seats, the trick area and the
    // hand, one above another.
    height:
      2 * m.seatHeight +
      2 * m.gap +
      trickAreaHeight(combination.trick) +
      handHeight(combination),
  };
}

function combinations(hand: HandRowCounts | null): Combination[] {
  const handRows: (0 | 1 | 2)[] = !hand ? [0] : hand.bottom > 0 ? [1, 2] : [1];
  const result: Combination[] = [];
  // The order is the order of preference between combinations that allow
  // cards of the same size.
  for (const table of ["cross", "stacked"] as const) {
    for (const trick of ["cross", "row"] as const) {
      for (const rows of handRows)
        result.push({ table, trick, handRows: rows });
    }
  }
  return result;
}

/** Sizes that differ by less than this are the same size. */
const SAME_SIZE = 1e-9;

function choose(space: TableSpace): {
  combination: Combination;
  cardWidth: number;
  fits: boolean;
} {
  const m = METRICS;
  const all = combinations(space.hand).map((combination) => ({
    combination,
    needs: needs(combination, space.hand),
  }));

  let best: { combination: Combination; cardWidth: number } | undefined;
  for (const each of all) {
    const cardWidth = Math.min(
      space.width / each.needs.width,
      space.height / each.needs.height,
      m.cardWidthMax,
    );
    if (cardWidth < m.cardWidthMin) continue;
    if (!best || cardWidth > best.cardWidth + SAME_SIZE) {
      best = { combination: each.combination, cardWidth };
    }
  }
  if (best) return { ...best, fits: true };

  // Nothing fits, so the cards are at their smallest and the page scrolls.
  // It should scroll down and not sideways: of the combinations narrow
  // enough, take the shortest; if none is, the narrowest.
  const cardWidth = m.cardWidthMin;
  const narrowEnough = all.filter(
    (each) => each.needs.width * cardWidth <= space.width,
  );
  let least: (typeof all)[number] | undefined;
  for (const each of narrowEnough.length > 0 ? narrowEnough : all) {
    const measure = narrowEnough.length > 0 ? "height" : "width";
    if (!least || each.needs[measure] < least.needs[measure] - SAME_SIZE) {
      least = each;
    }
  }
  return {
    combination: least?.combination ?? {
      table: "stacked",
      trick: "row",
      handRows: space.hand ? 1 : 0,
    },
    cardWidth,
    fits: false,
  };
}

function placeRow(
  count: number,
  cardWidth: number,
  area: Rect,
  y: number,
  firstZ: number,
): CardPlace[] {
  const m = METRICS;
  const step =
    count > 1
      ? Math.min(
          Math.max(
            (area.width - cardWidth) / (count - 1),
            m.handStepMin * cardWidth,
          ),
          m.handStepMax * cardWidth,
        )
      : 0;
  const rowWidth = cardWidth + Math.max(count - 1, 0) * step;
  const left = area.x + (area.width - rowWidth) / 2;
  return Array.from({ length: count }, (_, i) => ({
    x: left + i * step,
    y,
    z: firstZ + i,
  }));
}

/**
 * Lays the table out in the space it is given: the largest cards that fit,
 * and the arrangement that allows them.
 */
export function layoutTable(space: TableSpace): TableLayout {
  const m = METRICS;
  const { combination, cardWidth: c, fits } = choose(space);
  const required = needs(combination, space.hand);
  // A table too wide for its space is laid out at the width it needs.
  const width = Math.max(space.width, required.width * c);

  const gap = m.gap * c;
  const seat = { width: m.seatWidth * c, height: m.seatHeight * c };
  const padding = m.trickPadding * c;
  const areaHeight = trickAreaHeight(combination.trick) * c;

  let seats: Record<Position, Rect>;
  let trickArea: Rect;
  if (combination.table === "cross") {
    const areaWidth = Math.min(
      width - 2 * seat.width - 2 * gap,
      (TRICK_ROW_WIDTH_MAX + 2 * m.trickPadding) * c,
    );
    const left = (width - areaWidth - 2 * seat.width - 2 * gap) / 2;
    const areaY = seat.height + gap;
    trickArea = {
      x: left + seat.width + gap,
      y: areaY,
      width: areaWidth,
      height: areaHeight,
    };
    const centred = trickArea.x + (areaWidth - seat.width) / 2;
    const beside = areaY + (areaHeight - seat.height) / 2;
    seats = {
      top: { x: centred, y: 0, ...seat },
      left: { x: left, y: beside, ...seat },
      right: { x: trickArea.x + areaWidth + gap, y: beside, ...seat },
      bottom: { x: centred, y: areaY + areaHeight + gap, ...seat },
    };
  } else {
    // The seats are listed in the order of play from the viewer, reading
    // across and then down.
    const cell = {
      width: Math.min((width - gap) / 2, m.seatWidthMax * c),
      height: seat.height,
    };
    const left = (width - 2 * cell.width - gap) / 2;
    const right = left + cell.width + gap;
    const second = cell.height + gap;
    seats = {
      bottom: { x: left, y: 0, ...cell },
      left: { x: right, y: 0, ...cell },
      top: { x: left, y: second, ...cell },
      right: { x: right, y: second, ...cell },
    };
    trickArea = {
      x: 0,
      y: 2 * cell.height + 2 * gap,
      width,
      height: areaHeight,
    };
  }

  const box = trickBoxSize(combination.trick, c, trickArea.width - 2 * padding);
  const trickBox = {
    x: trickArea.x + (trickArea.width - box.width) / 2,
    y: trickArea.y + padding,
    ...box,
  };

  const tableBottom =
    combination.table === "cross"
      ? seats.bottom.y + seat.height
      : trickArea.y + areaHeight;

  let hand: HandLayout | null = null;
  let height = tableBottom;
  if (space.hand && combination.handRows !== 0) {
    const rows = combination.handRows;
    const area = {
      x: 0,
      y: tableBottom + gap,
      width,
      height: (m.cardHeight + (rows === 2 ? m.handRowOffset : 0)) * c,
    };
    const cards =
      rows === 2
        ? [
            ...placeRow(space.hand.top, c, area, area.y, 0),
            ...placeRow(
              space.hand.bottom,
              c,
              area,
              area.y + m.handRowOffset * c,
              space.hand.top,
            ),
          ]
        : placeRow(space.hand.top + space.hand.bottom, c, area, area.y, 0);
    hand = { area, rows, cards };
    height = area.y + area.height;
  }

  return {
    cardWidth: c,
    cardHeight: m.cardHeight * c,
    table: combination.table,
    trick: combination.trick,
    fits,
    size: { width, height },
    seats,
    trickArea,
    trickBox,
    hand,
  };
}
