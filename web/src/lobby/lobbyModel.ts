import { JoinOption, type Occupant } from "../gen/nommie/v1/game_pb";
import type { LobbyGame, LobbyLists } from "../gen/nommie/v1/lobby_pb";

/** The seats at every table. */
export const SEATS = 4;

/** Which of the lobby's lists a game is in. */
export type ListKind = "mine" | "toJoin" | "toWatch";

/** The hero's three figures, from the lists as received. */
export interface LobbyStats {
  /** The games to join. */
  readonly joinable: number;
  /** The free seats across the games to join; an AI player's is not free. */
  readonly seats: number;
  /** The started games among "My games" and "Games to watch". */
  readonly inProgress: number;
}

export function lobbyStats(lists: LobbyLists): LobbyStats {
  return {
    joinable: lists.gamesToJoin.length,
    seats: lists.gamesToJoin.reduce(
      (sum, game) => sum + SEATS - occupied(game),
      0,
    ),
    inProgress: [...lists.myGames, ...lists.gamesToWatch].filter(
      (game) => game.started,
    ).length,
  };
}

/** The seats that hold a person or an AI player. */
export function occupied(game: LobbyGame): number {
  return game.seats.filter((seat) => seat.kind.case !== undefined).length;
}

/** What a search looks at in a game, live or finished. */
export interface Searchable {
  readonly name: string;
  readonly gameId: bigint;
  /** The occupants of its seats. */
  readonly seats: readonly Occupant[];
}

/**
 * Whether a game matches a search: the query, trimmed and compared without
 * regard to case, is part of its name, its id in decimal, or the name of a
 * person at its table, the person an AI player plays for included. A blank
 * query matches every game.
 */
export function matches(game: Searchable, query: string): boolean {
  const wanted = query.trim().toLowerCase();
  if (wanted === "") return true;
  const texts = [game.name, String(game.gameId), ...peopleOf(game.seats)];
  return texts.some((text) => text.toLowerCase().includes(wanted));
}

function peopleOf(seats: readonly Occupant[]): string[] {
  return seats.flatMap((seat) => {
    switch (seat.kind.case) {
      case "human":
        return [seat.kind.value.displayName];
      case "ai": {
        const original = seat.kind.value.original;
        return original ? [original.displayName] : [];
      }
      default:
        return [];
    }
  });
}

/** The display name of the host, if a seat holds them. */
export function hostName(game: LobbyGame): string | null {
  for (const seat of game.seats) {
    if (
      seat.kind.case === "human" &&
      seat.kind.value.userId === game.hostUserId
    ) {
      return seat.kind.value.displayName;
    }
  }
  return null;
}

/** The controls a card shows. */
export interface CardControls {
  /** The link or button that leads to the table, if any. */
  readonly enter: "goTo" | "rejoin" | "join" | null;
  /** Joining takes an AI player's place, which the card says. */
  readonly aiSeat: boolean;
  readonly watch: boolean;
  readonly delete: boolean;
}

export function cardControls(
  list: ListKind,
  game: LobbyGame,
  userId: bigint,
): CardControls {
  switch (list) {
    case "mine": {
      const seated = game.seats.some(
        (seat) =>
          seat.kind.case === "human" && seat.kind.value.userId === userId,
      );
      return {
        enter: seated ? "goTo" : "rejoin",
        aiSeat: false,
        watch: false,
        delete: game.hostUserId === userId,
      };
    }
    case "toJoin":
      return {
        enter: "join",
        aiSeat: game.join === JoinOption.AI_SEAT,
        watch: true,
        delete: false,
      };
    case "toWatch":
      return { enter: null, aiSeat: false, watch: true, delete: false };
  }
}

/** How long ago a game was created, in the unit its words use. */
export type Age =
  | { readonly unit: "justNow" }
  | { readonly unit: "minutes" | "hours" | "days"; readonly n: number };

const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;

/**
 * "just now" under a minute, then whole minutes under an hour, whole hours
 * under a day, and whole days, each rounded down. A time in the future is
 * "just now".
 */
export function ageOf(createdMs: number, nowMs: number): Age {
  const elapsed = nowMs - createdMs;
  if (elapsed < MINUTE_MS) return { unit: "justNow" };
  if (elapsed < HOUR_MS) {
    return { unit: "minutes", n: Math.floor(elapsed / MINUTE_MS) };
  }
  if (elapsed < DAY_MS) {
    return { unit: "hours", n: Math.floor(elapsed / HOUR_MS) };
  }
  return { unit: "days", n: Math.floor(elapsed / DAY_MS) };
}
