import { useState } from "react";
import type { Card } from "../gen/nommie/v1/game_pb";
import { cardsOfRow, cardsOfRows, sameCard, suitCounts } from "./cards";
import { oneRow, splitHand } from "./handRows";
import {
  layoutTable,
  type HandRowCounts,
  type Size,
  type TableLayout,
} from "./layout";

/** The width of the column beside the table, in pixels. */
export const SIDE_COLUMN_WIDTH = 320;

/**
 * The column goes beside the table when the cards keep at least this share
 * of the size they would have without it: keeping the status and the scores
 * in view is worth a little of the cards' size.
 */
export const SIDE_COLUMN_SHARE = 0.9;

export interface PlacedTable {
  readonly layout: TableLayout;
  /** The hand's cards in the order of `layout.hand.cards`. */
  readonly hand: readonly Card[];
  /** Whether the side column goes beside the table or below it. */
  readonly side: "beside" | "below";
}

/**
 * Lays the table out, and chooses where the side column goes: beside the
 * table only where the table, in the space the column leaves, fits, keeps
 * `SIDE_COLUMN_SHARE` of the card size it would have in the whole space,
 * and keeps its arrangement: the column never turns the cross of seats
 * into the stacked table.
 */
export function placeTable(
  space: Size,
  hand: HandRowCounts | null,
): { layout: TableLayout; side: "beside" | "below" } {
  const full = layoutTable({ ...space, hand });
  const narrowed = layoutTable({
    width: space.width - SIDE_COLUMN_WIDTH,
    height: space.height,
    hand,
  });
  return narrowed.fits &&
    narrowed.cardWidth >= SIDE_COLUMN_SHARE * full.cardWidth &&
    narrowed.table === full.table
    ? { layout: narrowed, side: "beside" }
    : { layout: full, side: "below" };
}

/** A split of a hand into two rows, kept for the round it was made in. */
interface KeptSplit {
  readonly round: number;
  readonly rows: readonly [readonly Card[], readonly Card[]];
}

function holds(hand: readonly Card[], card: Card): boolean {
  return hand.some((each) => sameCard(each, card));
}

/**
 * Lays the table out in the space it has, keeping a hand's split into two
 * rows until the hand fits in one row or the round ends, so that cards never
 * move between rows as they are played. The side column goes beside the
 * table only where that costs the cards little size and keeps their
 * arrangement.
 */
export function useTableLayout(
  space: Size,
  hand: readonly Card[] | null,
  round: number,
): PlacedTable {
  const [kept, setKept] = useState<KeptSplit | null>(null);

  // The rows the hand would have: the kept split less the cards played, or
  // a new split. Whether it is used depends on the layout.
  let rows: readonly [readonly Card[], readonly Card[]] = [[], []];
  let keeping = false;
  if (hand) {
    const keptRows = kept?.round === round ? kept.rows : null;
    keeping =
      keptRows !== null &&
      hand.every((card) => keptRows.some((row) => holds(row, card)));
    rows =
      keeping && keptRows
        ? [
            keptRows[0].filter((card) => holds(hand, card)),
            keptRows[1].filter((card) => holds(hand, card)),
          ]
        : cardsOfRows(hand, splitHand(suitCounts(hand)));
  }

  const counts = hand ? { top: rows[0].length, bottom: rows[1].length } : null;
  const { layout, side } = placeTable(space, counts);

  const twoRows = hand !== null && layout.hand?.rows === 2;
  if (twoRows && !keeping) {
    setKept({ round, rows });
  } else if (!twoRows && kept !== null) {
    setKept(null);
  }

  return {
    layout,
    hand: !hand
      ? []
      : twoRows
        ? [...rows[0], ...rows[1]]
        : cardsOfRow(hand, oneRow(suitCounts(hand))),
    side,
  };
}
