import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import type { Occupant } from "../gen/nommie/v1/game_pb";
import {
  FinishedGameSchema,
  type FinishedGame,
  type ListFinishedGamesResponseSchema,
} from "../gen/nommie/v1/lobby_pb";
import { ai, human } from "./gameSnapshots";

/**
 * A `ListFinishedGames` handler that answers no games, for a test that
 * opens the lobby and does not look at its finished games. Without one,
 * the request is refused and retried, and the reconnecting indicator
 * shows.
 */
export function noFinishedGames(): MessageInitShape<
  typeof ListFinishedGamesResponseSchema
> {
  return { games: [], nextPageToken: "" };
}

/**
 * A finished game, with whatever a test does not say filled in: game 1,
 * "Friday game", ended at 2026-06-01 18:30 UTC, Sam (user 1) at seat 1
 * and Kim (user 3) at seat 3 with two AI players, Sam the one winner.
 * `endedAtMs` null sends no end. `seats` may be occupants or undefined
 * for a seat sent with none.
 */
export function finishedGameEntry(
  fields: {
    readonly gameId?: bigint;
    readonly name?: string;
    readonly endedAtMs?: number | null;
    readonly seats?: readonly (Occupant | undefined)[];
    readonly scores?: readonly number[];
    readonly won?: readonly boolean[];
  } = {},
): FinishedGame {
  const seats = fields.seats ?? [human(1, "Sam"), ai(), human(3, "Kim"), ai()];
  const scores = fields.scores ?? [120, 80, 95, 60];
  const won = fields.won ?? [true, false, false, false];
  const endedAtMs =
    fields.endedAtMs === undefined
      ? Date.UTC(2026, 5, 1, 18, 30)
      : fields.endedAtMs;
  return create(FinishedGameSchema, {
    gameId: fields.gameId ?? 1n,
    name: fields.name ?? "Friday game",
    ...(endedAtMs === null ? {} : { endedAt: timestampFromMs(endedAtMs) }),
    seats: seats.map((occupant, index) => ({
      ...(occupant ? { occupant } : {}),
      score: scores[index] ?? 0,
      won: won[index] ?? false,
    })),
  });
}
