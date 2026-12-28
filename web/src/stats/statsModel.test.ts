import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  BidStatsSchema,
  MeanSchema,
  TallySchema,
  type BidStats,
} from "../gen/nommie/v1/stats_pb";
import { compared } from "../test/stats";
import { bidRows, meanOf, percentOf } from "./statsModel";

const tally = (count: number, of: number) => create(TallySchema, { count, of });
const mean = (total: number, count: number) =>
  create(MeanSchema, { total: BigInt(total), count });

/** The nearest whole number to `top / bottom`, halves up, in integers. */
const halfUp = (top: number, bottom: number) =>
  Number((2n * BigInt(top) + BigInt(bottom)) / (2n * BigInt(bottom)));

describe("percentOf", () => {
  it.each([0, 1, 2, 3, 4])("is null from %s instances", (of) => {
    for (let count = 0; count <= of; count++) {
      expect(percentOf(tally(count, of))).toBeNull();
    }
  });

  it("is a percentage from 5 instances, none and all included", () => {
    expect(percentOf(tally(0, 5))).toBe(0);
    expect(percentOf(tally(1, 5))).toBe(20);
    expect(percentOf(tally(5, 5))).toBe(100);
  });

  it.each([
    [1, 8, 13],
    [5, 8, 63],
    [7, 8, 88],
    [1, 200, 1],
    [1, 40, 3],
    [2, 6, 33],
    [4, 6, 67],
  ])("rounds %s of %s to %s, halves up", (count, of, expected) => {
    expect(percentOf(tally(count, of))).toBe(expected);
  });

  it("is the nearest whole number, halves up, of every tally up to 400", () => {
    for (let of = 5; of <= 400; of++) {
      for (let count = 0; count <= of; count++) {
        const got = percentOf(tally(count, of));
        const want = halfUp(100 * count, of);
        if (got !== want) {
          expect({ count, of, got }).toEqual({ count, of, got: want });
        }
      }
    }
  });
});

describe("meanOf", () => {
  it.each([0, 1, 2, 3, 4])("is null from %s instances", (count) => {
    expect(meanOf(mean(100 * count, count))).toBeNull();
  });

  it("is a mean from 5 instances", () => {
    expect(meanOf(mean(500, 5))).toBe(100);
    expect(meanOf(mean(0, 5))).toBe(0);
  });

  it.each([
    [15, 6, 3],
    [9, 6, 2],
    [1875, 10, 188],
    [1874, 10, 187],
    [1105, 10, 111],
  ])("rounds %s over %s to %s, halves up", (total, count, expected) => {
    expect(meanOf(mean(total, count))).toBe(expected);
  });
});

describe("bidRows", () => {
  const bids = (
    part: (bid: number) => ReturnType<typeof compared>,
  ): BidStats[] =>
    Array.from({ length: 14 }, (_, bid) =>
      create(BidStatsSchema, { bid, made: part(bid) }),
    );

  it("has a row for each bid from 0 to 6 and one for 7 and over", () => {
    const rows = bidRows(bids(() => compared([1, 10], [2, 10])));
    expect(rows.map((row) => [row.bid, row.orMore])).toEqual([
      ...[0, 1, 2, 3, 4, 5, 6].map((bid) => [bid, false]),
      [7, true],
    ]);
  });

  it("keeps each bid below 7 as it is", () => {
    const rows = bidRows(
      bids((bid) => compared([bid, 20 + bid], [bid + 1, 30 + bid])),
    );
    for (let bid = 0; bid < 7; bid++) {
      expect(rows[bid]?.made.others).toMatchObject({
        count: bid,
        of: 20 + bid,
      });
      expect(rows[bid]?.made.caller).toMatchObject({
        count: bid + 1,
        of: 30 + bid,
      });
    }
  });

  it("adds up 7 to 13, each part by itself", () => {
    const rows = bidRows(
      bids((bid) =>
        bid < 7
          ? compared([99, 100], [99, 100])
          : compared([bid, 2 * bid], [1, bid]),
      ),
    );
    // 7 + 8 + ... + 13 = 70.
    expect(rows[7]?.made.others).toMatchObject({ count: 70, of: 140 });
    expect(rows[7]?.made.caller).toMatchObject({ count: 7, of: 70 });
  });

  it("applies the limit to the group, not to each bid in it", () => {
    const rows = bidRows(
      bids((bid) =>
        compared([bid >= 9 ? 1 : 0, bid >= 9 ? 1 : 0], [0, bid >= 10 ? 1 : 0]),
      ),
    );
    // Others have 5 instances of 7 and over, the caller 4.
    expect(percentOf(rows[7]?.made.others)).toBe(100);
    expect(percentOf(rows[7]?.made.caller)).toBeNull();
  });
});
