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

describe("percentOf", () => {
  it("is null below 5 instances", () => {
    expect(percentOf(tally(4, 4))).toBeNull();
    expect(percentOf(tally(0, 0))).toBeNull();
  });

  it("is a percentage from 5 instances, none and all included", () => {
    expect(percentOf(tally(0, 5))).toBe(0);
    expect(percentOf(tally(1, 5))).toBe(20);
    expect(percentOf(tally(5, 5))).toBe(100);
  });

  it.each([
    [1, 8, 13],
    [5, 8, 63],
    [2, 6, 33],
  ])("rounds %s of %s to %s, halves up", (count, of, expected) => {
    expect(percentOf(tally(count, of))).toBe(expected);
  });
});

describe("meanOf", () => {
  it("is null below 5 instances", () => {
    expect(meanOf(mean(400, 4))).toBeNull();
    expect(meanOf(mean(500, 5))).toBe(100);
  });

  it.each([
    [1875, 10, 188],
    [1874, 10, 187],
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
});
