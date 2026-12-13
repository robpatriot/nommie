import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  GameProgressSchema,
  Seat,
  Trump,
  type GameProgress,
  type RoundResult,
} from "../gen/nommie/v1/game_pb";
import { roundResult } from "../test/gameSnapshots";
import { gameStats } from "./gameStats";

function game(
  completed: readonly RoundResult[],
  totals: readonly number[] = [0, 0, 0, 0],
): GameProgress {
  return create(GameProgressSchema, {
    completed: [...completed],
    totals: [...totals],
  });
}

type Init = Parameters<typeof roundResult>[0];

/** A round with every seat scoring 0 unless given. */
function round(init: Init = {}): RoundResult {
  return roundResult({
    scores: [0, 0, 0, 0],
    tricks: [0, 0, 0, 0],
    made: [false, false, false, false],
    ...init,
  });
}

const SEATS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4];

describe("gameStats", () => {
  describe("with no rounds", () => {
    const stats = gameStats(game([], [0, 0, 0, 0]));

    it("counts none, and lists no trump and no chooser", () => {
      expect(stats.rounds).toBe(0);
      expect(stats.commonTrumps).toEqual([]);
      expect(stats.commonTrumpCount).toBe(0);
      expect(stats.topChoosers).toEqual([]);
      expect(stats.topChooserCount).toBe(0);
    });

    it("gives every seat zero in every figure", () => {
      for (const seat of stats.seats) {
        expect(seat).toMatchObject({
          finalScore: 0,
          bidsMade: 0,
          accuracyPercent: 0,
          roundsWon: 0,
          totalTricks: 0,
          biggestRound: 0,
        });
      }
    });
  });

  it("counts the completed rounds (1)", () => {
    expect(gameStats(game([round(), round(), round()])).rounds).toBe(3);
  });

  it("holds seats 1 to 4 in that order (9)", () => {
    expect(gameStats(game([round()])).seats.map((s) => s.seat)).toEqual(SEATS);
  });

  it("takes each final score from the totals, not from the rounds (2)", () => {
    const stats = gameStats(
      game([round({ scores: [10, 10, 10, 10] })], [41, 42, 43, 44]),
    );
    expect(stats.seats.map((s) => s.finalScore)).toEqual([41, 42, 43, 44]);
  });

  describe("bids made and accuracy (3, 4)", () => {
    it("counts the rounds whose made entry is true, whatever bids and tricks say", () => {
      const stats = gameStats(
        game([
          round({
            bids: [2, 2, 2, 2],
            tricks: [2, 2, 2, 2],
            made: [false, true, false, true],
          }),
          round({
            bids: [1, 1, 1, 1],
            tricks: [0, 0, 0, 0],
            made: [false, true, true, false],
          }),
        ]),
      );
      expect(stats.seats.map((s) => s.bidsMade)).toEqual([0, 2, 1, 1]);
    });

    it("rounds the percentage to the nearest whole number", () => {
      const three = gameStats(
        game([
          round({ made: [true, true, false, false] }),
          round({ made: [true, false, false, false] }),
          round({ made: [false, true, false, false] }),
        ]),
      );
      // 2 of 3 is 66.67, 0 of 3 is 0.
      expect(three.seats.map((s) => s.accuracyPercent)).toEqual([67, 67, 0, 0]);

      const third = gameStats(
        game([round({ made: [true, false, false, false] }), round(), round()]),
      );
      // 1 of 3 is 33.33.
      expect(third.seats[0]?.accuracyPercent).toBe(33);

      const eighth = gameStats(
        game([
          round({ made: [true, false, false, false] }),
          ...Array.from({ length: 7 }, () => round()),
        ]),
      );
      // 1 of 8 is 12.5, which Math.round takes to 13.
      expect(eighth.seats[0]?.accuracyPercent).toBe(13);
    });

    it("is 100 when every bid was made", () => {
      const stats = gameStats(
        game([
          round({ made: [true, true, true, true] }),
          round({ made: [true, true, true, true] }),
        ]),
      );
      expect(stats.seats.map((s) => s.accuracyPercent)).toEqual([
        100, 100, 100, 100,
      ]);
    });
  });

  describe("rounds won (5)", () => {
    it("counts the rounds a seat scored above 0 and no seat scored more", () => {
      const stats = gameStats(
        game([
          round({ scores: [11, 1, 10, 0] }),
          round({ scores: [0, 12, 11, 10] }),
          round({ scores: [3, 12, 1, 0] }),
        ]),
      );
      expect(stats.seats.map((s) => s.roundsWon)).toEqual([1, 2, 0, 0]);
    });

    it("counts a round for every seat level at the top", () => {
      const stats = gameStats(
        game([
          round({ scores: [0, 11, 11, 4] }),
          round({ scores: [12, 12, 12, 12] }),
        ]),
      );
      expect(stats.seats.map((s) => s.roundsWon)).toEqual([1, 2, 2, 1]);
    });

    it("counts a round in which every seat scored 0 for nobody", () => {
      const stats = gameStats(game([round(), round()]));
      expect(stats.seats.map((s) => s.roundsWon)).toEqual([0, 0, 0, 0]);
    });
  });

  describe("tricks and the biggest round (6)", () => {
    it("sums each seat's tricks and takes its largest score", () => {
      const stats = gameStats(
        game([
          round({ tricks: [1, 2, 0, 3], scores: [11, 12, 0, 13] }),
          round({ tricks: [4, 0, 1, 1], scores: [14, 0, 6, 2] }),
          round({ tricks: [0, 1, 1, 0], scores: [0, 11, 5, 0] }),
        ]),
      );
      expect(stats.seats.map((s) => s.totalTricks)).toEqual([5, 3, 2, 4]);
      expect(stats.seats.map((s) => s.biggestRound)).toEqual([14, 12, 6, 13]);
    });
  });

  describe("the most common trump (7)", () => {
    it("lists the trump chosen in the most rounds, with its count", () => {
      const stats = gameStats(
        game([
          round({ trump: Trump.CLUBS }),
          round({ trump: Trump.HEARTS }),
          round({ trump: Trump.CLUBS }),
        ]),
      );
      expect(stats.commonTrumps).toEqual([Trump.CLUBS]);
      expect(stats.commonTrumpCount).toBe(2);
    });

    it("lists trumps chosen equally often as spades, hearts, clubs, diamonds, no trumps", () => {
      const stats = gameStats(
        game([
          round({ trump: Trump.NONE }),
          round({ trump: Trump.DIAMONDS }),
          round({ trump: Trump.CLUBS }),
          round({ trump: Trump.HEARTS }),
          round({ trump: Trump.SPADES }),
        ]),
      );
      expect(stats.commonTrumps).toEqual([
        Trump.SPADES,
        Trump.HEARTS,
        Trump.CLUBS,
        Trump.DIAMONDS,
        Trump.NONE,
      ]);
      expect(stats.commonTrumpCount).toBe(1);
    });

    it("lists only the trumps level at the top", () => {
      const stats = gameStats(
        game([
          round({ trump: Trump.NONE }),
          round({ trump: Trump.DIAMONDS }),
          round({ trump: Trump.NONE }),
          round({ trump: Trump.DIAMONDS }),
          round({ trump: Trump.HEARTS }),
        ]),
      );
      expect(stats.commonTrumps).toEqual([Trump.DIAMONDS, Trump.NONE]);
      expect(stats.commonTrumpCount).toBe(2);
    });

    it("does not count an unspecified trump", () => {
      const stats = gameStats(
        game([
          round({ trump: Trump.UNSPECIFIED }),
          round({ trump: Trump.UNSPECIFIED }),
          round({ trump: Trump.SPADES }),
        ]),
      );
      expect(stats.commonTrumps).toEqual([Trump.SPADES]);
      expect(stats.commonTrumpCount).toBe(1);
    });

    it("lists none when every trump is unspecified", () => {
      const stats = gameStats(game([round(), round()]));
      expect(stats.commonTrumps).toEqual([]);
      expect(stats.commonTrumpCount).toBe(0);
    });
  });

  describe("the top trump choosers (8)", () => {
    it("lists the seat that chose in the most rounds, with its count", () => {
      const stats = gameStats(
        game([
          round({ trumpChooser: Seat.SEAT_3 }),
          round({ trumpChooser: Seat.SEAT_2 }),
          round({ trumpChooser: Seat.SEAT_3 }),
        ]),
      );
      expect(stats.topChoosers).toEqual([Seat.SEAT_3]);
      expect(stats.topChooserCount).toBe(2);
    });

    it("lists seats level at the top in seat order from seat 1", () => {
      const stats = gameStats(
        game([
          round({ trumpChooser: Seat.SEAT_4 }),
          round({ trumpChooser: Seat.SEAT_2 }),
          round({ trumpChooser: Seat.SEAT_4 }),
          round({ trumpChooser: Seat.SEAT_3 }),
          round({ trumpChooser: Seat.SEAT_2 }),
          round({ trumpChooser: Seat.SEAT_1 }),
        ]),
      );
      expect(stats.topChoosers).toEqual([Seat.SEAT_2, Seat.SEAT_4]);
      expect(stats.topChooserCount).toBe(2);
    });

    it("does not count an unspecified chooser", () => {
      const stats = gameStats(
        game([
          round({ trumpChooser: Seat.SEAT_UNSPECIFIED }),
          round({ trumpChooser: Seat.SEAT_UNSPECIFIED }),
          round({ trumpChooser: Seat.SEAT_4 }),
        ]),
      );
      expect(stats.topChoosers).toEqual([Seat.SEAT_4]);
      expect(stats.topChooserCount).toBe(1);
    });

    it("lists none when no chooser is specified", () => {
      const stats = gameStats(game([round()]));
      expect(stats.topChoosers).toEqual([]);
      expect(stats.topChooserCount).toBe(0);
    });
  });

  it("reads the missing entries of a short round as 0 or false", () => {
    const stats = gameStats(
      game([
        roundResult({
          scores: [5],
          tricks: [2],
          made: [true],
          trump: Trump.SPADES,
          trumpChooser: Seat.SEAT_1,
        }),
      ]),
    );
    expect(stats.seats).toHaveLength(4);
    expect(stats.seats.map((s) => s.bidsMade)).toEqual([1, 0, 0, 0]);
    expect(stats.seats.map((s) => s.totalTricks)).toEqual([2, 0, 0, 0]);
    expect(stats.seats.map((s) => s.biggestRound)).toEqual([5, 0, 0, 0]);
    expect(stats.seats.map((s) => s.roundsWon)).toEqual([1, 0, 0, 0]);
  });
});
