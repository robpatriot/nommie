// Games as the server sends them, for tests and for the table's gallery.

import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  AbandonedStateSchema,
  AiDifficulty,
  type AiOfferSchema,
  BiddingStateSchema,
  BidReason,
  CardSchema,
  FinishedStateSchema,
  GameProgressSchema,
  GameSnapshotSchema,
  JoinOption,
  OccupantSchema,
  PlayingStateSchema,
  PregameStateSchema,
  Rank,
  RoundResultSchema,
  RoundStateSchema,
  Seat,
  Suit,
  TrickSchema,
  Trump,
  TrumpSelectionStateSchema,
  type Card,
  type GameSnapshot,
  type Occupant,
  type RoundResult,
  type Trick,
} from "../gen/nommie/v1/game_pb";

const RANKS: Readonly<Record<string, Rank>> = {
  "2": Rank.TWO,
  "3": Rank.THREE,
  "4": Rank.FOUR,
  "5": Rank.FIVE,
  "6": Rank.SIX,
  "7": Rank.SEVEN,
  "8": Rank.EIGHT,
  "9": Rank.NINE,
  "10": Rank.TEN,
  J: Rank.JACK,
  Q: Rank.QUEEN,
  K: Rank.KING,
  A: Rank.ACE,
};

const SUITS: Readonly<Record<string, Suit>> = {
  C: Suit.CLUBS,
  D: Suit.DIAMONDS,
  H: Suit.HEARTS,
  S: Suit.SPADES,
};

/** A card written as its rank and its suit's letter: "QH", "10S". */
export function card(name: string): Card {
  const rank = RANKS[name.slice(0, -1)];
  const suit = SUITS[name.slice(-1)];
  if (rank === undefined || suit === undefined) {
    throw new Error(`no such card: ${name}`);
  }
  return create(CardSchema, { rank, suit });
}

export function cards(names: string): Card[] {
  return names.split(" ").filter(Boolean).map(card);
}

export function human(userId: number, displayName: string): Occupant {
  return create(OccupantSchema, {
    kind: {
      case: "human",
      value: { userId: BigInt(userId), displayName },
    },
  });
}

/**
 * An AI player, Reckoner at its strong difficulty and version 1.0, in a
 * seat named "HAL", unless told otherwise; given a name, one playing for
 * that human, who left. A personality given is given with its name, which
 * defaults to none.
 */
export function ai(
  playingFor?: string,
  player: {
    readonly personality?: string;
    readonly name?: string;
    readonly major?: number;
    readonly minor?: number;
    /** The seat's name, drawn by the server. */
    readonly displayName?: string;
  } = {},
): Occupant {
  return create(OccupantSchema, {
    kind: {
      case: "ai",
      value: {
        personality: player.personality ?? "reckoner",
        name: player.name ?? (player.personality ? "" : "Reckoner"),
        difficulty: AiDifficulty.STRONG,
        version: { major: player.major ?? 1, minor: player.minor ?? 0 },
        displayName: player.displayName ?? "HAL",
        ...(playingFor
          ? { original: { userId: 99n, displayName: playingFor } }
          : {}),
      },
    },
  });
}

/** Two humans, Sam at seat 1 and Kim at seat 3, and two AI players. */
export const DEFAULT_SEATS: readonly Occupant[] = [
  human(1, "Sam"),
  ai(),
  human(3, "Kim"),
  ai(),
];

/** A completed trick: who led it, the card each seat played and who won. */
export interface TrickSpec {
  readonly leader: Seat;
  /** The card each seat played, the first being seat 1's. */
  readonly cards: readonly Card[];
  readonly winner: Seat;
}

export function trick(spec: TrickSpec): Trick {
  return create(TrickSchema, {
    leader: spec.leader,
    cards: [...spec.cards],
    winner: spec.winner,
  });
}

/** A completed round, as the server states it. */
export function roundResult(
  init: MessageInitShape<typeof RoundResultSchema>,
): RoundResult {
  return create(RoundResultSchema, init);
}

export interface TableOptions {
  readonly seats?: readonly Occupant[];
  /** The seat the viewer plays; omitted, a spectator. */
  readonly viewer?: Seat;
  /** The seat the viewer left, which an AI plays for them. */
  readonly awayFrom?: Seat;
  readonly round?: number;
  readonly dealer?: Seat;
  readonly toAct?: Seat;
  /** The viewer's cards. Given only to someone playing a seat. */
  readonly hand?: readonly Card[];
  readonly handSize?: number;
  readonly totals?: readonly number[];
  readonly version?: bigint;
  /** The completed rounds, oldest first. */
  readonly completed?: readonly RoundResult[];
  /** The last trick of the round completed most recently. */
  readonly lastTrick?: TrickSpec;
  /** The host's user id. Default 0. */
  readonly hostUserId?: number;
  /** Default false. */
  readonly canTakeSeatBack?: boolean;
  /** Default false. */
  readonly leaveEndsGame?: boolean;
}

function progress(options: TableOptions) {
  return create(GameProgressSchema, {
    seats: [...(options.seats ?? DEFAULT_SEATS)],
    totals: [...(options.totals ?? [0, 0, 0, 0])],
    completed: [...(options.completed ?? [])],
    lastTrick: options.lastTrick ? trick(options.lastTrick) : undefined,
    hostUserId: BigInt(options.hostUserId ?? 0),
    canTakeSeatBack: options.canTakeSeatBack ?? false,
    leaveEndsGame: options.leaveEndsGame ?? false,
  });
}

function roundState(options: TableOptions) {
  const hand = options.viewer ? [...(options.hand ?? [])] : [];
  const handSize = options.handSize ?? hand.length;
  return create(RoundStateSchema, {
    number: options.round ?? 1,
    dealer: options.dealer ?? Seat.SEAT_4,
    handSize,
    toAct: options.toAct ?? Seat.SEAT_1,
    cardsHeld: [handSize, handSize, handSize, handSize],
    hand,
  });
}

/** Whether the viewer plays the seat whose turn it is. */
function viewerToAct(options: TableOptions): boolean {
  return (
    options.viewer !== undefined &&
    options.viewer === (options.toAct ?? Seat.SEAT_1)
  );
}

function snapshot(
  options: {
    readonly viewer?: Seat;
    readonly awayFrom?: Seat;
    readonly version?: bigint;
  },
  state: MessageInitShape<typeof GameSnapshotSchema>["state"],
): GameSnapshot {
  return create(GameSnapshotSchema, {
    gameId: 7n,
    name: "Sam’s game",
    version: options.version ?? 1n,
    viewer: {
      seat: options.viewer ?? Seat.SEAT_UNSPECIFIED,
      awayFrom: options.awayFrom ?? Seat.SEAT_UNSPECIFIED,
    },
    state,
  });
}

/**
 * A round being bid. `bids` are those made so far, by seat. `refused` gives
 * the bids the viewer may not make, with the reason; every other bid in
 * range is allowed. The options are listed only when the viewer is to act.
 */
export function biddingGame(
  options: TableOptions & {
    readonly bids?: readonly (readonly [Seat, number])[];
    readonly refused?: Readonly<Record<number, BidReason>>;
  } = {},
): GameSnapshot {
  const round = roundState(options);
  return snapshot(options, {
    case: "bidding",
    value: create(BiddingStateSchema, {
      game: progress(options),
      round,
      bids: (options.bids ?? []).map(([seat, tricks]) => ({ seat, tricks })),
      options: viewerToAct(options)
        ? Array.from({ length: round.handSize + 1 }, (_, tricks) => ({
            tricks,
            refused: options.refused?.[tricks] ?? BidReason.UNSPECIFIED,
          }))
        : [],
    }),
  });
}

/** Every trump, in the order the server lists them. */
const ALL_TRUMPS = [
  Trump.CLUBS,
  Trump.DIAMONDS,
  Trump.HEARTS,
  Trump.SPADES,
  Trump.NONE,
];

/**
 * A round awaiting its trump, with every seat's bid. The choices are listed
 * only when the viewer is to act.
 */
export function trumpGame(
  options: TableOptions & { readonly bids?: readonly number[] } = {},
): GameSnapshot {
  return snapshot(options, {
    case: "trumpSelection",
    value: create(TrumpSelectionStateSchema, {
      game: progress(options),
      round: roundState(options),
      bids: [...(options.bids ?? [1, 2, 3, 2])],
      choices: viewerToAct(options) ? ALL_TRUMPS : [],
    }),
  });
}

/**
 * A round being played. `plays` is the current trick, from its leader. The
 * completed tricks are given in full by `tricks`, or as a count of empty
 * ones by `tricksDone`.
 */
export function playingGame(
  options: TableOptions & {
    readonly bids?: readonly number[];
    readonly trump?: Trump;
    readonly tricksWon?: readonly number[];
    /** How many tricks of the round are complete, when `tricks` is not given. */
    readonly tricksDone?: number;
    /** The round's completed tricks, in order. */
    readonly tricks?: readonly TrickSpec[];
    readonly leader?: Seat;
    readonly plays?: readonly Card[];
    readonly playable?: readonly Card[];
  } = {},
): GameSnapshot {
  return snapshot(options, {
    case: "playing",
    value: create(PlayingStateSchema, {
      game: progress(options),
      round: roundState(options),
      bids: [...(options.bids ?? [1, 2, 3, 2])],
      trump: options.trump ?? Trump.HEARTS,
      tricks: options.tricks
        ? options.tricks.map(trick)
        : Array.from({ length: options.tricksDone ?? 0 }, () =>
            create(TrickSchema, {}),
          ),
      tricksWon: [...(options.tricksWon ?? [0, 0, 0, 0])],
      leader: options.leader ?? Seat.SEAT_1,
      plays: [...(options.plays ?? [])],
      playable: [...(options.playable ?? [])],
    }),
  });
}

/** A finished game, with its winners. */
export function finishedGame(
  options: TableOptions & { readonly winners?: readonly Seat[] } = {},
): GameSnapshot {
  return snapshot(options, {
    case: "finished",
    value: create(FinishedStateSchema, {
      game: progress(options),
      winners: [...(options.winners ?? [Seat.SEAT_1])],
    }),
  });
}

/**
 * A game kept as abandoned when its last human left. A free seat is an
 * occupant with no kind; `seats: []` sends no seats.
 */
export function abandonedGame(
  options: {
    readonly seats?: readonly Occupant[];
    /** The seat the viewer plays; omitted, a spectator. */
    readonly viewer?: Seat;
    /** The seat the viewer left. */
    readonly awayFrom?: Seat;
    readonly version?: bigint;
  } = {},
): GameSnapshot {
  return snapshot(options, {
    case: "abandoned",
    value: create(AbandonedStateSchema, {
      seats: [...(options.seats ?? DEFAULT_SEATS)],
    }),
  });
}

const ALL_SEATS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4];

/** The AI players the server offers today, in its order. */
export const OFFERED_AI: readonly MessageInitShape<typeof AiOfferSchema>[] = [
  {
    personality: "reckoner",
    name: "Reckoner",
    difficulties: [AiDifficulty.STRONG],
  },
  {
    personality: "random",
    name: "Random",
    difficulties: [AiDifficulty.STRONG, AiDifficulty.MEDIUM, AiDifficulty.WEAK],
  },
];

/** A game not yet started, as the server sends it. */
export function pregameGame(
  options: {
    /** The four seats; null is a free seat. Default: Sam (user 1), then three free. */
    readonly seats?: readonly (Occupant | null)[];
    /** The seats whose human has marked ready. Default: none. */
    readonly ready?: readonly Seat[];
    /** Default 1. */
    readonly hostUserId?: number;
    /** The seat the viewer plays; omitted, a visitor. */
    readonly viewer?: Seat;
    /**
     * Default: not offered for a seated viewer; else a free seat if one is
     * free, else an AI's seat if an AI is seated, else full.
     */
    readonly join?: JoinOption;
    /** Default false. */
    readonly leaveDeletesGame?: boolean;
    /** The seats whose AI player is no longer offered. Default: none. */
    readonly unoffered?: readonly Seat[];
    /** The AI players a host may choose. Default: OFFERED_AI. */
    readonly offered?: readonly MessageInitShape<typeof AiOfferSchema>[];
    readonly version?: bigint;
  } = {},
): GameSnapshot {
  const seats = options.seats ?? [human(1, "Sam"), null, null, null];
  const ready = new Set(options.ready ?? []);
  const hostUserId = BigInt(options.hostUserId ?? 1);
  const occupantAt = (seat: Seat) => seats[seat - 1] ?? null;
  const kindAt = (seat: Seat) => occupantAt(seat)?.kind;
  const free = ALL_SEATS.filter((seat) => !occupantAt(seat));
  const notReady = ALL_SEATS.filter(
    (seat) => kindAt(seat)?.case === "human" && !ready.has(seat),
  );
  const viewerKind =
    options.viewer === undefined ? undefined : kindAt(options.viewer);
  const viewerIsHost =
    viewerKind?.case === "human" && viewerKind.value.userId === hostUserId;
  const defaultJoin = () => {
    if (options.viewer !== undefined) return JoinOption.NOT_OFFERED;
    if (free.length > 0) return JoinOption.FREE_SEAT;
    if (ALL_SEATS.some((seat) => kindAt(seat)?.case === "ai")) {
      return JoinOption.AI_SEAT;
    }
    return JoinOption.FULL;
  };
  return snapshot(options, {
    case: "pregame",
    value: create(PregameStateSchema, {
      seats: ALL_SEATS.map((seat) => ({
        occupant: occupantAt(seat) ?? undefined,
        ready: ready.has(seat),
      })),
      hostUserId,
      freeSeats: free,
      notReadySeats: notReady,
      viewerIsHost,
      join: options.join ?? defaultJoin(),
      leaveDeletesGame: options.leaveDeletesGame ?? false,
      unofferedAiSeats: [...(options.unoffered ?? [])],
      offeredAi: [...(options.offered ?? OFFERED_AI)],
    }),
  });
}
