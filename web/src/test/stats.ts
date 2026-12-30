import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { Trump } from "../gen/nommie/v1/game_pb";
import {
  GetStatsResponseSchema,
  type GetStatsResponse,
} from "../gen/nommie/v1/stats_pb";

type Compared = { others: Counts; caller: Counts };
type Counts = { count: number; of: number };

/** A figure: everyone else's counts, then the caller's. */
export function compared(
  others: readonly [number, number],
  caller: readonly [number, number],
): Compared {
  return {
    others: { count: others[0], of: others[1] },
    caller: { count: caller[0], of: caller[1] },
  };
}

const NOTHING = compared([0, 0], [0, 0]);

const ENDED = timestampFromMs(Date.UTC(2026, 11, 14, 20, 0));

/**
 * The stats as the server sends them, with whatever a test does not say
 * filled in: 148 games with enough of everything for each of everyone
 * else's figures, the caller being user 1, holding the longest run and
 * seventh on the leaderboard.
 */
export function someStats(
  fields: Exclude<
    MessageInitShape<typeof GetStatsResponseSchema>,
    GetStatsResponse
  > = {},
): GetStatsResponse {
  const player = (
    personality: string,
    name: string,
    version: { major: number; minor: number },
    picked: number,
    score: number,
  ) => ({
    personality,
    name,
    version,
    picked: { count: picked, of: 300 },
    score: { total: BigInt(score * picked), count: picked },
    won: { count: Math.round(picked / 4), of: picked },
    bidsMade: { count: picked * 14, of: picked * 26 },
    beaten: compared([picked, picked * 3], [2, 6]),
  });
  return create(GetStatsResponseSchema, {
    games: 148,
    rounds: 3848,
    tricks: 27232,
    bidsMade: compared([2700, 5000], [89, 156]),
    byBid: Array.from({ length: 14 }, (_, bid) => ({
      bid,
      made: compared(
        [Math.max(1, 71 - 6 * bid), 100],
        bid < 6 ? [12 - bid, 24 - 2 * bid] : [1, 1],
      ),
    })),
    byHandSize: Array.from({ length: 12 }, (_, index) => ({
      cards: index + 2,
      made: compared([66 - 3 * index, 100], [6 - (index % 4), 12]),
    })),
    dealer: compared([47, 100], [19, 39]),
    notDealer: compared([56, 100], [70, 117]),
    trumps: [
      Trump.CLUBS,
      Trump.DIAMONDS,
      Trump.HEARTS,
      Trump.SPADES,
      Trump.NONE,
    ].map((trump, index) => ({
      trump,
      chosen: compared([[18, 17, 27, 31, 7][index] ?? 0, 100], [8, 42]),
      made: compared([50, 100], trump === Trump.NONE ? [1, 3] : [4, 8]),
    })),
    winningScore: { total: 27676n, count: 148 },
    halfwayLeader: { count: 87, of: 140 },
    records: {
      highestScore: {
        userId: 3n,
        displayName: "Kim",
        value: 241,
        endedAt: ENDED,
      },
      longestRun: {
        userId: 1n,
        displayName: "Sam",
        value: 13,
        endedAt: ENDED,
      },
      highestBid: {
        userId: 4n,
        displayName: "Alex",
        value: 9,
        endedAt: ENDED,
      },
      biggestWin: {
        userId: 3n,
        displayName: "Kim",
        value: 74,
        endedAt: ENDED,
      },
      biggestComeback: {
        userId: 4n,
        displayName: "Alex",
        value: 48,
        endedAt: ENDED,
      },
    },
    aiPlayers: [
      player("reckoner", "Reckoner", { major: 2, minor: 0 }, 180, 197),
      player("strategist", "Strategist", { major: 1, minor: 3 }, 48, 154),
      player("tactician", "Tactician", { major: 1, minor: 4 }, 36, 152),
      player("heuristic", "Heuristic", { major: 1, minor: 1 }, 24, 110),
      player("random", "Random", { major: 1, minor: 0 }, 12, 82),
    ],
    characters: {
      boldest: {
        userId: 3n,
        displayName: "Kim",
        share: { count: 1610, of: 4600 },
      },
      mostCautious: {
        userId: 1n,
        displayName: "Sam",
        share: { count: 270, of: 1104 },
      },
      zeroSpecialist: {
        userId: 4n,
        displayName: "Alex",
        share: { count: 52, of: 260 },
      },
      trumpDevotee: {
        userId: 5n,
        displayName: "Robin",
        share: { count: 21, of: 50 },
        trump: Trump.HEARTS,
      },
    },
    leaderboard: {
      gamesNeeded: 5,
      callerGames: 6,
      places: [
        place(1, 3n, "Kim", 4212, 25, 11),
        place(2, 4n, "Alex", 1500, 10, 3),
        place(2, 5n, "Robin", 1200, 8, 2),
        place(4, 6n, "Jo", 1773, 12, 3),
        place(5, 7n, "Max", 731, 5, 1),
        place(7, 1n, "Sam", 811, 6, 1),
      ],
    },
    ...fields,
  });
}

/** A place on the leaderboard: the points and the wins are of the games. */
export function place(
  position: number,
  userId: bigint,
  displayName: string,
  points: number,
  games: number,
  won: number,
) {
  return {
    position,
    userId,
    displayName,
    score: { total: BigInt(points), count: games },
    won: { count: won, of: games },
  };
}

/** The stats before any game has finished. */
export function noStats(): GetStatsResponse {
  return create(GetStatsResponseSchema, {
    bidsMade: NOTHING,
    records: {},
    leaderboard: { gamesNeeded: 5 },
  });
}

/** The stats after one game of the caller's, against three Reckoners. */
export function sparseStats(): GetStatsResponse {
  const full = someStats();
  return someStats({
    games: 1,
    rounds: 26,
    tricks: 184,
    bidsMade: compared([0, 0], [14, 26]),
    byBid: full.byBid.map(({ bid }) => ({
      bid,
      made: compared([0, 0], bid < 3 ? [3, 7] : [1, bid < 7 ? 1 : 0]),
    })),
    byHandSize: full.byHandSize.map(({ cards }) => ({
      cards,
      made: compared([0, 0], cards === 2 ? [2, 4] : [1, 2]),
    })),
    dealer: compared([0, 0], [3, 6]),
    notDealer: compared([0, 0], [11, 20]),
    trumps: full.trumps.map(({ trump }) => ({
      trump,
      chosen: compared([0, 0], [1, 5]),
      made: compared([0, 0], [1, 1]),
    })),
    characters: undefined,
    leaderboard: { gamesNeeded: 5, callerGames: 1 },
    winningScore: { total: 190n, count: 1 },
    halfwayLeader: { count: 1, of: 1 },
    records: {
      highestScore: {
        userId: 1n,
        displayName: "Sam",
        value: 160,
        endedAt: ENDED,
      },
    },
    aiPlayers: full.aiPlayers.map(({ personality, name, version }, index) => ({
      personality,
      name,
      ...(version ? { version } : {}),
      picked: { count: index === 0 ? 3 : 0, of: 3 },
      score: { total: index === 0 ? 540n : 0n, count: index === 0 ? 3 : 0 },
      won: { count: 0, of: index === 0 ? 3 : 0 },
      bidsMade: { count: index === 0 ? 40 : 0, of: index === 0 ? 78 : 0 },
      beaten: compared([0, 0], [0, index === 0 ? 3 : 0]),
    })),
  });
}
