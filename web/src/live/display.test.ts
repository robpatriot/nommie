import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  GameSnapshotSchema,
  Seat,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import {
  biddingGame,
  cards,
  finishedGame,
  playingGame,
  roundResult,
  trumpGame,
  type TrickSpec,
} from "../test/gameSnapshots";
import { DEFAULT_PAUSES, holdFor, type PauseSettings } from "./display";

const TRICKS: readonly TrickSpec[] = [
  { leader: Seat.SEAT_1, cards: cards("2S 3S 4S 5S"), winner: Seat.SEAT_4 },
  { leader: Seat.SEAT_4, cards: cards("2D 3D 4D 5D"), winner: Seat.SEAT_3 },
  { leader: Seat.SEAT_3, cards: cards("6S 7S 8S 9S"), winner: Seat.SEAT_1 },
  { leader: Seat.SEAT_1, cards: cards("6D 7D 8D 9D"), winner: Seat.SEAT_2 },
];

function results(count: number, handSize: number) {
  return Array.from({ length: count }, () =>
    roundResult({
      dealer: Seat.SEAT_4,
      bids: [1, 1, 1, 0],
      tricks: [1, 1, 1, 0],
      scores: [11, 11, 11, 10],
      handSize,
      trumpChooser: Seat.SEAT_1,
      made: [true, true, true, true],
    }),
  );
}

/** A round being played, with `done` of its tricks complete. */
function playing(
  done: number,
  options: { round?: number; handSize?: number } = {},
): GameSnapshot {
  return playingGame({
    viewer: Seat.SEAT_1,
    round: options.round ?? 1,
    handSize: options.handSize ?? 5,
    hand: cards("2H"),
    tricks: TRICKS.slice(0, done),
  });
}

const LAST = TRICKS[3];

/** The snapshots a round's end can lead to, each with `completed` rounds. */
const AFTER_ROUND = {
  bidding: (completed = 1) =>
    biddingGame({
      viewer: Seat.SEAT_1,
      round: completed + 1,
      completed: results(completed, 3),
      lastTrick: LAST,
    }),
  trumpSelection: (completed = 1) =>
    trumpGame({
      viewer: Seat.SEAT_1,
      round: completed + 1,
      completed: results(completed, 3),
      lastTrick: LAST,
    }),
  "playing, no trick complete": (completed = 1) =>
    playingGame({
      viewer: Seat.SEAT_1,
      round: completed + 1,
      handSize: 5,
      completed: results(completed, 3),
      lastTrick: LAST,
    }),
  finished: (completed = 1) =>
    finishedGame({
      viewer: Seat.SEAT_1,
      completed: results(completed, 3),
      lastTrick: LAST,
    }),
} as const;

const SECONDS = (seconds: number): PauseSettings => ({
  ...DEFAULT_PAUSES,
  seconds,
});

describe("holdFor: a trick", () => {
  it("is held when exactly one more trick of the same round has completed", () => {
    expect(holdFor(playing(1), playing(2), DEFAULT_PAUSES)).toBe("trick");
    expect(holdFor(playing(0), playing(1), DEFAULT_PAUSES)).toBe("trick");
  });

  it.each([
    ["no more tricks", playing(1), playing(1)],
    ["two more tricks", playing(1), playing(3)],
    ["fewer tricks", playing(2), playing(1)],
    ["one more trick but another round", playing(1), playing(2, { round: 2 })],
  ])("is not held with %s", (_, before, next) => {
    expect(holdFor(before, next, DEFAULT_PAUSES)).toBeNull();
  });

  it("is not the round's end when the last trick has not completed", () => {
    expect(
      holdFor(
        playing(1, { handSize: 5 }),
        AFTER_ROUND.bidding(),
        DEFAULT_PAUSES,
      ),
    ).toBeNull();
  });
});

describe("holdFor: the end of a round", () => {
  const before = () => playing(2, { handSize: 3 });

  it.each(Object.entries(AFTER_ROUND))(
    "is held when the next snapshot is %s with the round completed",
    (_, next) => {
      expect(holdFor(before(), next(), DEFAULT_PAUSES)).toBe("round");
    },
  );

  it.each(Object.entries(AFTER_ROUND))(
    "is not held to %s when more than one round completed",
    (_, next) => {
      expect(holdFor(before(), next(2), DEFAULT_PAUSES)).toBeNull();
    },
  );

  it("is not held when no round completed", () => {
    expect(
      holdFor(before(), AFTER_ROUND.bidding(0), DEFAULT_PAUSES),
    ).toBeNull();
  });

  it("is not held when the snapshot has no last trick", () => {
    const next = AFTER_ROUND.bidding();
    if (next.state.case !== "bidding" || !next.state.value.game) {
      throw new Error("not a bidding game");
    }
    next.state.value.game.lastTrick = undefined;
    expect(holdFor(before(), next, DEFAULT_PAUSES)).toBeNull();
  });

  it("is not held when the round's last trick was not the one before", () => {
    expect(
      holdFor(
        playing(1, { handSize: 3 }),
        AFTER_ROUND.bidding(),
        DEFAULT_PAUSES,
      ),
    ).toBeNull();
  });

  it("is not held when a trick of the next round has completed", () => {
    const next = playingGame({
      viewer: Seat.SEAT_1,
      round: 2,
      handSize: 5,
      tricks: TRICKS.slice(0, 1),
      completed: results(1, 3),
      lastTrick: LAST,
    });
    expect(holdFor(before(), next, DEFAULT_PAUSES)).toBeNull();
  });
});

describe("holdFor: the settings", () => {
  const trickPair = [playing(1), playing(2)] as const;
  const roundPair = [
    playing(2, { handSize: 3 }),
    AFTER_ROUND.bidding(),
  ] as const;

  it("holds no trick with betweenTricks false, and still holds a round", () => {
    const pauses = { ...DEFAULT_PAUSES, betweenTricks: false };
    expect(holdFor(...trickPair, pauses)).toBeNull();
    expect(holdFor(...roundPair, pauses)).toBe("round");
  });

  it("holds no round with endOfRound false, and still holds a trick", () => {
    const pauses = { ...DEFAULT_PAUSES, endOfRound: false };
    expect(holdFor(...roundPair, pauses)).toBeNull();
    expect(holdFor(...trickPair, pauses)).toBe("trick");
  });

  it("holds nothing with no seconds", () => {
    expect(holdFor(...trickPair, SECONDS(0))).toBeNull();
    expect(holdFor(...roundPair, SECONDS(0))).toBeNull();
  });

  it("holds with any positive length", () => {
    expect(holdFor(...trickPair, SECONDS(5))).toBe("trick");
    expect(holdFor(...roundPair, SECONDS(0.5))).toBe("round");
  });
});

describe("holdFor: games that are not being played", () => {
  const pregame = () =>
    create(GameSnapshotSchema, {
      gameId: 7n,
      state: { case: "pregame", value: {} },
    });
  const abandoned = () =>
    create(GameSnapshotSchema, {
      gameId: 7n,
      state: { case: "abandoned", value: {} },
    });

  it.each([
    ["from pregame", pregame(), playing(1)],
    ["from abandoned", abandoned(), playing(1)],
    ["to pregame", playing(1), pregame()],
    ["to abandoned", playing(1), abandoned()],
    ["from pregame to abandoned", pregame(), abandoned()],
    [
      "from a round being bid",
      biddingGame({ viewer: Seat.SEAT_1 }),
      playing(1),
    ],
  ])("starts no hold %s", (_, before, next) => {
    expect(holdFor(before, next, DEFAULT_PAUSES)).toBeNull();
  });
});
