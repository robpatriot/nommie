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
/**
 * Where the trick area's pills go: in its top corners, beside the trick's
 * cards, or in a strip of their own above them.
 */
export type PillPlace = "corners" | "strip";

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
 * size. The one exception is the strip above the hand, whose sizes are
 * pixels in `SPACING`.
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
  /**
   * The space between the strip and the cards: how far a chosen card's
   * top, with its ring, rises above its place, so that it stays clear of
   * the strip. It follows the chosen card's transform and ring in
   * PlayingCard.module.css.
   */
  handChosenRise: 0.18,
  /** The space between the hand's panel's sides and bottom and what it
   * holds. */
  handPadding: 0.15,

  /** The space between the trick area's edge and its cards. */
  trickPadding: 0.2,
  /** How far a card of the cross lies from the centre, towards its seat. */
  trickCrossX: 0.42,
  trickCrossY: 0.38,
  /** The furthest a card of the cross is moved to keep edges apart. */
  trickJitter: 0.06,
  /**
   * The distance between the cards of the row, at its tightest and loosest.
   * Below one card's width, so the cards always overlap and read as a pile.
   */
  trickRowStepMin: 0.6,
  trickRowStepMax: 0.75,
  /** How far the second and fourth cards of the row are raised. */
  trickRowRaise: [0, 0.14, 0, 0.168],
  trickLabelGap: 0.08,
  trickLabelHeight: 0.35,

  /**
   * The two pills at the trick area's top corners. Their size is fixed, so
   * that whether they clear the cards is known without measuring them: the
   * widest text they hold is a bid count such as 13/13.
   */
  trickPillWidth: 0.72,
  trickPillHeight: 0.4,
  /** The distance from a pill to the trick area's edges. */
  trickPillInset: 0.12,
  /** The least space between a pill and a card of the trick beside it. */
  trickPillClear: 0.08,

  /**
   * The pictures beside the cross's trick, which some themes draw. Their
   * proportions are those of the pictures' files.
   */
  pictureWidth: 0.56,
  pictureHeight: 1.9,
  /** The least space on either side of a picture, across. */
  pictureClear: 0.1,
} as const;

/**
 * The strip above the hand, in pixels. It holds text, whose size follows
 * the font and not the cards. The values are those of the CSS at the
 * default font size: the button's height, and --space-3 above it. The
 * space below it is the chosen card's, `METRICS.handChosenRise`.
 */
export const SPACING = {
  stripHeight: 29,
  stripAbove: 12,
} as const;

/** The strip and the space above it, in pixels. */
const STRIP_SPAN = SPACING.stripAbove + SPACING.stripHeight;

const TRICK_ROW_RAISE_MAX = Math.max(...METRICS.trickRowRaise);

/** The widths of the row's cards, tightest and loosest. */
const TRICK_ROW_WIDTH_MIN = 1 + 3 * METRICS.trickRowStepMin;
const TRICK_ROW_WIDTH_MAX = 1 + 3 * METRICS.trickRowStepMax;

/** What a pill and the space on either side of it take from the trick
 * area's width, in card widths. */
const PILL_SPAN =
  METRICS.trickPillInset + METRICS.trickPillWidth + METRICS.trickPillClear;

/**
 * How wide, in card widths, the cards are that come as high as the pills,
 * at their narrowest: only the top card of the cross, moved its furthest
 * either way, and every card of the row. The cards of the cross beside it
 * start below the pills.
 */
function trickTopWidth(trick: TrickArrangement): number {
  return trick === "cross" ? 1 + 2 * METRICS.trickJitter : TRICK_ROW_WIDTH_MIN;
}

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
    return {
      x,
      y,
      z,
      label: {
        // A label is centred under its card and as wide as the distance
        // between cards: the cards' middles are that far apart, so the
        // labels lie side by side and never run into each other.
        x: x + (cardWidth - step) / 2,
        // Every label is on one line, below the cards that are not raised:
        // under its own raised card it would lie over the card beside it.
        y: (TRICK_ROW_RAISE_MAX + m.cardHeight + m.trickLabelGap) * cardWidth,
        width: step,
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
  /** The panel that frames the strip and the cards, as wide as the table. */
  panel: Rect;
  /** The strip above the cards, across the panel inside its padding. */
  strip: Rect;
  /** Where the cards go. */
  area: Rect;
  rows: 1 | 2;
  /**
   * One place for each card: the top row from left to right, then the
   * bottom row. In one row, every card of the hand is in it.
   */
  cards: CardPlace[];
}

export interface PillsLayout {
  place: PillPlace;
  /** The bids made against the cards dealt, at the left. */
  bids: Rect;
  /** The trump, at the right. */
  trump: Rect;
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
  /** The pills, within the trick area. */
  pills: PillsLayout;
  /**
   * The two pictures, within the trick area on either side of the trick's
   * box. Null where they would not fit, and always for the stacked table.
   */
  pictures: { left: Rect; right: Rect } | null;
  /** Null for someone watching. */
  hand: HandLayout | null;
}

interface Combination {
  table: TableArrangement;
  trick: TrickArrangement;
  pills: PillPlace;
  handRows: 0 | 1 | 2;
}

function longestRow(combination: Combination, hand: HandRowCounts): number {
  return combination.handRows === 2
    ? Math.max(hand.top, hand.bottom)
    : hand.top + hand.bottom;
}

/** A height of so many card widths and so many pixels. */
interface Height {
  cards: number;
  px: number;
}

/** What the hand's panel and the gap above it take, down. */
function handHeight(combination: Combination): Height {
  const m = METRICS;
  if (combination.handRows === 0) return { cards: 0, px: 0 };
  return {
    cards:
      m.gap +
      m.cardHeight +
      m.handChosenRise +
      m.handPadding +
      (combination.handRows === 2 ? m.handRowOffset : 0),
    px: STRIP_SPAN,
  };
}

/** How far below the trick area's top its box starts, in card widths. */
function trickBoxTop(pills: PillPlace): number {
  const m = METRICS;
  return pills === "corners"
    ? m.trickPadding
    : 2 * m.trickPillInset + m.trickPillHeight;
}

function trickAreaHeight(combination: Combination): number {
  return (
    trickBoxTop(combination.pills) +
    trickBoxSize(combination.trick, 1).height +
    METRICS.trickPadding
  );
}

/** The least width of the trick area, in card widths. With the pills in
 * the corners, it leaves room for them beside the highest cards. */
function trickAreaWidth(combination: Combination): number {
  const fitsBox =
    trickBoxSize(combination.trick, 1, 0).width + 2 * METRICS.trickPadding;
  return combination.pills === "corners"
    ? Math.max(fitsBox, trickTopWidth(combination.trick) + 2 * PILL_SPAN)
    : fitsBox;
}

/** What a combination needs: across in card widths, down in card widths
 * and pixels. */
function needs(
  combination: Combination,
  hand: HandRowCounts | null,
): { width: number; height: Height } {
  const m = METRICS;
  const trickWidth = trickAreaWidth(combination);
  const handWidth = hand
    ? 2 * m.handPadding +
      1 +
      Math.max(longestRow(combination, hand) - 1, 0) * m.handStepMin
    : 0;
  const tableWidth =
    combination.table === "cross"
      ? 2 * m.seatWidth + 2 * m.gap + trickWidth
      : Math.max(2 * m.seatWidth + m.gap, trickWidth);
  // Both tables are two seats, the trick area and the hand, one above
  // another.
  const handNeeds = handHeight(combination);
  return {
    width: Math.max(tableWidth, handWidth),
    height: {
      cards:
        2 * m.seatHeight +
        2 * m.gap +
        trickAreaHeight(combination) +
        handNeeds.cards,
      px: handNeeds.px,
    },
  };
}

function combinations(hand: HandRowCounts | null): Combination[] {
  const handRows: (0 | 1 | 2)[] = !hand ? [0] : hand.bottom > 0 ? [1, 2] : [1];
  const result: Combination[] = [];
  // The trick follows the table. Around the cross of the seats, each card
  // lies towards the seat that played it, which names its player; under
  // stacked seats no card lies towards its seat, so the row names each one.
  // The order is the order of preference between combinations that allow
  // cards of the same size.
  for (const [table, trick] of [
    ["cross", "cross"],
    ["stacked", "row"],
  ] as const) {
    for (const pills of ["corners", "strip"] as const) {
      for (const rows of handRows) {
        result.push({ table, trick, pills, handRows: rows });
      }
    }
  }
  return result;
}

/** Sizes that differ by less than this are the same size. */
const SAME_SIZE = 1e-9;

/**
 * The cross of seats is used when its cards are at least this share of the
 * largest any combination allows.
 */
export const CROSS_PREFERENCE = 0.9;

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

  const sized = all.map((each) => ({
    ...each,
    cardWidth: Math.min(
      space.width / each.needs.width,
      (space.height - each.needs.height.px) / each.needs.height.cards,
      m.cardWidthMax,
    ),
  }));
  const fitting = sized.filter((each) => each.cardWidth >= m.cardWidthMin);
  if (fitting.length > 0) {
    // The cross of seats is preferred whenever its cards are nearly as
    // large as any: being taller, it would otherwise lose to the stacked
    // table wherever height is short, and appear only with room to spare.
    const largest = Math.max(...fitting.map((each) => each.cardWidth));
    const cross = fitting.filter(
      (each) =>
        each.combination.table === "cross" &&
        each.cardWidth >= CROSS_PREFERENCE * largest - SAME_SIZE,
    );
    let best: (typeof fitting)[number] | undefined;
    for (const each of cross.length > 0 ? cross : fitting) {
      if (!best || each.cardWidth > best.cardWidth + SAME_SIZE) best = each;
    }
    if (best) {
      return {
        combination: best.combination,
        cardWidth: best.cardWidth,
        fits: true,
      };
    }
  }

  // Nothing fits, so the cards are at their smallest and the page scrolls.
  // It should scroll down and not sideways: of the combinations narrow
  // enough, take the shortest, the cross of seats if it is among them; if
  // none is narrow enough, the narrowest.
  const cardWidth = m.cardWidthMin;
  const narrowEnough = all.filter(
    (each) => each.needs.width * cardWidth <= space.width,
  );
  const narrowCross = narrowEnough.filter(
    (each) => each.combination.table === "cross",
  );
  const pool =
    narrowCross.length > 0
      ? narrowCross
      : narrowEnough.length > 0
        ? narrowEnough
        : all;
  const measure = (each: (typeof all)[number]): number =>
    narrowEnough.length > 0
      ? each.needs.height.cards * cardWidth + each.needs.height.px
      : each.needs.width;
  let least: (typeof all)[number] | undefined;
  for (const each of pool) {
    if (!least || measure(each) < measure(least) - SAME_SIZE) least = each;
  }
  return {
    combination: least?.combination ?? {
      table: "stacked",
      trick: "row",
      pills: "strip",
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
  const areaHeight = trickAreaHeight(combination) * c;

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

  // With the pills in the corners, the row grows only as far as they let it.
  const box = trickBoxSize(
    combination.trick,
    c,
    trickArea.width -
      2 * (combination.pills === "corners" ? PILL_SPAN * c : padding),
  );
  const trickBox = {
    x: trickArea.x + (trickArea.width - box.width) / 2,
    y: trickArea.y + trickBoxTop(combination.pills) * c,
    ...box,
  };

  const pill = {
    y: trickArea.y + m.trickPillInset * c,
    width: m.trickPillWidth * c,
    height: m.trickPillHeight * c,
  };
  const pills: PillsLayout = {
    place: combination.pills,
    bids: { x: trickArea.x + m.trickPillInset * c, ...pill },
    trump: {
      x:
        trickArea.x +
        trickArea.width -
        (m.trickPillInset + m.trickPillWidth) * c,
      ...pill,
    },
  };

  const pictures =
    combination.table === "cross"
      ? placePictures(c, trickArea, trickBox, pill.y + pill.height)
      : null;

  const tableBottom =
    combination.table === "cross"
      ? seats.bottom.y + seat.height
      : trickArea.y + areaHeight;

  let hand: HandLayout | null = null;
  let height = tableBottom;
  if (space.hand && combination.handRows !== 0) {
    const rows = combination.handRows;
    const inset = m.handPadding * c;
    const top = tableBottom + gap;
    const strip = {
      x: inset,
      y: top + SPACING.stripAbove,
      width: width - 2 * inset,
      height: SPACING.stripHeight,
    };
    const area = {
      x: inset,
      y: strip.y + strip.height + m.handChosenRise * c,
      width: width - 2 * inset,
      height: (m.cardHeight + (rows === 2 ? m.handRowOffset : 0)) * c,
    };
    const panel = {
      x: 0,
      y: top,
      width,
      height: area.y + area.height + inset - top,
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
    hand = { panel, strip, area, rows, cards };
    height = panel.y + panel.height;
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
    pills,
    pictures,
    hand,
  };
}

/**
 * The pictures, each centred across the space between its side of the trick
 * area and the trick's box, and down the space below the pills; or null
 * where that space is too narrow.
 */
function placePictures(
  c: number,
  trickArea: Rect,
  trickBox: Rect,
  pillsBottom: number,
): { left: Rect; right: Rect } | null {
  const m = METRICS;
  const beside = trickBox.x - trickArea.x;
  if (beside < (m.pictureWidth + 2 * m.pictureClear) * c - SAME_SIZE) {
    return null;
  }
  const width = m.pictureWidth * c;
  const height = m.pictureHeight * c;
  const inset = (beside - width) / 2;
  const y =
    pillsBottom + (trickArea.y + trickArea.height - pillsBottom - height) / 2;
  return {
    left: { x: trickArea.x + inset, y, width, height },
    right: {
      x: trickArea.x + trickArea.width - inset - width,
      y,
      width,
      height,
    },
  };
}
