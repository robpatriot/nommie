// What the table shows, read from a snapshot. It works nothing out that the
// server has not said: every fact here is in the snapshot.

import {
  Seat,
  Trump,
  type BidOption,
  type Card,
  type GameProgress,
  type GameSnapshot,
  type RoundState,
} from "../gen/nommie/v1/game_pb";
import { POSITIONS, type Position } from "./layout";
import type { SeatName } from "./seatNames";

/** The phases the table is shown in. */
export type TablePhase = "bidding" | "trump" | "playing";

export interface SeatView {
  readonly seat: Seat;
  readonly position: Position;
  readonly name: SeatName;
  /** The viewer plays this seat. */
  readonly viewer: boolean;
  readonly dealer: boolean;
  readonly toAct: boolean;
  /** This round's bid, or null until it is made. */
  readonly bid: number | null;
  /** Tricks won this round, or null before play starts. */
  readonly won: number | null;
  /** Points over the whole game. */
  readonly total: number;
  /** Has the most points, and not every seat has as many. */
  readonly leading: boolean;
}

export interface TrickPlay {
  readonly position: Position;
  readonly seat: Seat;
  readonly card: Card;
}

export interface TableModel {
  readonly phase: TablePhase;
  readonly round: number;
  readonly handSize: number;
  /** Null until it is chosen. */
  readonly trump: Trump | null;
  /** The bids made so far, added up. */
  readonly bidsMade: number;
  /** The four seats, in the order of play from the seat at the bottom. */
  readonly seats: readonly SeatView[];
  readonly toAct: SeatView;
  /** The seat the viewer plays, or null for anyone not playing one. */
  readonly viewer: SeatView | null;
  /** Every bid in range, set only when it is the viewer's turn to bid. */
  readonly bidOptions: readonly BidOption[] | null;
  /** The trumps to choose from, set only when the viewer is to choose. */
  readonly trumpChoices: readonly Trump[] | null;
  /** The viewer's cards, or null for anyone not playing a seat. */
  readonly hand: readonly Card[] | null;
  /** The cards the viewer may play, set only when it is their turn to. */
  readonly playable: readonly Card[] | null;
  /** The trick in play, numbered from 1 within the round. */
  readonly trick: {
    readonly number: number;
    readonly plays: readonly TrickPlay[];
  };
}

/** The seat the viewer is shown at the bottom of the table. */
export function standingSeat(snapshot: GameSnapshot): Seat {
  const viewer = snapshot.viewer;
  if (viewer && viewer.seat !== Seat.SEAT_UNSPECIFIED) return viewer.seat;
  if (viewer && viewer.awayFrom !== Seat.SEAT_UNSPECIFIED)
    return viewer.awayFrom;
  return Seat.SEAT_1;
}

const SEATS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4] as const;

/** The seat `steps` places after `seat` in the order of play. */
function seatAfter(seat: Seat, steps: number): Seat {
  return SEATS[(seat - 1 + steps) % 4] ?? Seat.SEAT_1;
}

interface TableParts {
  readonly phase: TablePhase;
  readonly game: GameProgress | undefined;
  readonly round: RoundState | undefined;
  readonly bids: readonly (number | null)[];
  readonly won: readonly number[] | null;
  readonly trump: Trump | null;
  readonly playable: readonly Card[];
  readonly bidOptions: readonly BidOption[];
  readonly trumpChoices: readonly Trump[];
  readonly trick: { readonly number: number; readonly leader: Seat };
  readonly plays: readonly Card[];
}

function parts(snapshot: GameSnapshot): TableParts | null {
  const state = snapshot.state;
  switch (state.case) {
    case "bidding": {
      const bids: (number | null)[] = [null, null, null, null];
      for (const bid of state.value.bids) {
        bids[bid.seat - 1] = bid.tricks;
      }
      return {
        phase: "bidding",
        game: state.value.game,
        round: state.value.round,
        bids,
        won: null,
        trump: null,
        playable: [],
        bidOptions: state.value.options,
        trumpChoices: [],
        trick: { number: 1, leader: Seat.SEAT_UNSPECIFIED },
        plays: [],
      };
    }
    case "trumpSelection":
      return {
        phase: "trump",
        game: state.value.game,
        round: state.value.round,
        bids: state.value.bids,
        won: null,
        trump: null,
        playable: [],
        bidOptions: [],
        trumpChoices: state.value.choices,
        trick: { number: 1, leader: Seat.SEAT_UNSPECIFIED },
        plays: [],
      };
    case "playing":
      return {
        phase: "playing",
        game: state.value.game,
        round: state.value.round,
        bids: state.value.bids,
        won: state.value.tricksWon,
        trump: state.value.trump,
        playable: state.value.playable,
        bidOptions: [],
        trumpChoices: [],
        trick: {
          number: state.value.tricks.length + 1,
          leader: state.value.leader,
        },
        plays: state.value.plays,
      };
    default:
      return null;
  }
}

/**
 * The table as a snapshot describes it, or null when the game is not in a
 * phase the table shows. `names` is each seat's name, the first being seat
 * 1's.
 */
export function tableModel(
  snapshot: GameSnapshot,
  names: readonly (SeatName | null)[],
): TableModel | null {
  const p = parts(snapshot);
  if (!p?.game || !p.round) return null;
  const round = p.round;
  const totals = p.game.totals;

  const viewerSeat = snapshot.viewer?.seat ?? Seat.SEAT_UNSPECIFIED;
  const bottom = standingSeat(snapshot);
  const best = Math.max(...totals);
  const allLevel = totals.every((total) => total === best);

  const seats = POSITIONS.map((position, steps): SeatView => {
    const seat = seatAfter(bottom, steps);
    const index = seat - 1;
    const total = totals[index] ?? 0;
    return {
      seat,
      position,
      name: names[index] ?? { name: "", ai: false },
      viewer: seat === viewerSeat,
      dealer: seat === round.dealer,
      toAct: seat === round.toAct,
      bid: p.bids[index] ?? null,
      won: p.won ? (p.won[index] ?? 0) : null,
      total,
      leading: !allLevel && total === best,
    };
  });

  const positionOf = (seat: Seat): Position =>
    seats.find((each) => each.seat === seat)?.position ?? "bottom";
  const toAct = seats.find((each) => each.toAct) ?? seats[0];
  if (!toAct) return null;

  return {
    phase: p.phase,
    round: round.number,
    handSize: round.handSize,
    trump: p.trump,
    bidsMade: p.bids.reduce<number>((sum, bid) => sum + (bid ?? 0), 0),
    seats,
    toAct,
    viewer: seats.find((each) => each.viewer) ?? null,
    bidOptions: p.bidOptions.length > 0 ? p.bidOptions : null,
    trumpChoices: p.trumpChoices.length > 0 ? p.trumpChoices : null,
    hand: viewerSeat === Seat.SEAT_UNSPECIFIED ? null : round.hand,
    playable: p.playable.length > 0 ? p.playable : null,
    trick: {
      number: p.trick.number,
      plays: p.plays.map((card, steps) => {
        const seat = seatAfter(p.trick.leader, steps);
        return { seat, position: positionOf(seat), card };
      }),
    },
  };
}
