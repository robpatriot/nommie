// What the stats page works out from the counts the server sends.

import { create } from "@bufbuild/protobuf";
import {
  TallySchema,
  type BidStats,
  type ComparedTally,
  type Mean,
  type Tally,
} from "../gen/nommie/v1/stats_pb";

/** The fewest instances a percentage or a mean is shown from. */
export const ENOUGH = 5;

/** The bids from this one up are shown as one. */
export const TOP_BID = 7;

/** The whole percentage, halves up, or null from too few instances. */
export function percentOf(tally: Tally | undefined): number | null {
  if (!tally || tally.of < ENOUGH) return null;
  return Math.round((100 * tally.count) / tally.of);
}

/** The mean as a whole number, halves up, or null from too few instances. */
export function meanOf(mean: Mean | undefined): number | null {
  if (!mean || mean.count < ENOUGH) return null;
  return Math.round(Number(mean.total) / mean.count);
}

/**
 * The mean to one decimal place, halves up, or null of nothing. It has no
 * least number of instances: the server decides who is ranked.
 */
export function tenthsOf(mean: Mean | undefined): number | null {
  if (!mean || mean.count === 0) return null;
  return Math.round((10 * Number(mean.total)) / mean.count) / 10;
}

type Counts = Pick<Tally, "count" | "of">;

/** A figure's two parts, of which either may be unset. */
export interface Compared {
  readonly others?: Tally | undefined;
  readonly caller?: Tally | undefined;
}

export interface BidRow {
  readonly bid: number;
  /** Whether the row stands for every higher bid too. */
  readonly orMore: boolean;
  readonly made: Compared;
}

/** A row for each bid below `TOP_BID`, then one for the rest together. */
export function bidRows(bids: readonly BidStats[]): BidRow[] {
  const rows: BidRow[] = bids
    .filter((each) => each.bid < TOP_BID)
    .map((each) => ({ bid: each.bid, orMore: false, made: each.made ?? {} }));
  const top = bids.filter((each) => each.bid >= TOP_BID);
  if (top.length > 0) {
    rows.push({ bid: TOP_BID, orMore: true, made: sum(top) });
  }
  return rows;
}

function sum(bids: readonly BidStats[]): Compared {
  const part = (of: (made: ComparedTally) => Tally | undefined): Tally => {
    const total: Counts = { count: 0, of: 0 };
    for (const { made } of bids) {
      const tally = made && of(made);
      total.count += tally?.count ?? 0;
      total.of += tally?.of ?? 0;
    }
    return create(TallySchema, total);
  };
  return {
    others: part((made) => made.others),
    caller: part((made) => made.caller),
  };
}
