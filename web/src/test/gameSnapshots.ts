// Games as the server sends them, for tests and for the table's gallery.

import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  BiddingStateSchema,
  BidReason,
  CardSchema,
  GameProgressSchema,
  GameSnapshotSchema,
  OccupantSchema,
  PlayingStateSchema,
  Rank,
  RoundStateSchema,
  Seat,
  Suit,
  TrickSchema,
  Trump,
  TrumpSelectionStateSchema,
  type Card,
  type GameSnapshot,
  type Occupant,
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

/** An AI player; given a name, one playing for that human, who left. */
export function ai(playingFor?: string): Occupant {
  return create(OccupantSchema, {
    kind: {
      case: "ai",
      value: playingFor
        ? { original: { userId: 99n, displayName: playingFor } }
        : {},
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
}

function progress(options: TableOptions) {
  return create(GameProgressSchema, {
    seats: [...(options.seats ?? DEFAULT_SEATS)],
    totals: [...(options.totals ?? [0, 0, 0, 0])],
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
  options: TableOptions,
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

/** A round being played. `plays` is the current trick, from its leader. */
export function playingGame(
  options: TableOptions & {
    readonly bids?: readonly number[];
    readonly trump?: Trump;
    readonly tricksWon?: readonly number[];
    /** How many tricks of the round are complete. */
    readonly tricksDone?: number;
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
      tricks: Array.from({ length: options.tricksDone ?? 0 }, () =>
        create(TrickSchema, {}),
      ),
      tricksWon: [...(options.tricksWon ?? [0, 0, 0, 0])],
      leader: options.leader ?? Seat.SEAT_1,
      plays: [...(options.plays ?? [])],
      playable: [...(options.playable ?? [])],
    }),
  });
}
