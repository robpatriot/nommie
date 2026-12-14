// What the table shows, read from a snapshot. It works nothing out that the
// server has not said: every fact here is in the snapshot.

import {
  Seat,
  Trump,
  type AiPlayer,
  type BidOption,
  type Card,
  type GameProgress,
  type GameSnapshot,
  type RoundState,
  type Trick,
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
  /** The AI player that plays the seat, or null for a human. */
  readonly ai: AiPlayer | null;
  readonly dealer: boolean;
  readonly toAct: boolean;
  /** Won the trick held on the table. */
  readonly wonTrick: boolean;
  /** This round's bid, or null until it is made. */
  readonly bid: number | null;
  /** Tricks won this round, or null before play starts. */
  readonly won: number | null;
  /** Points over the whole game. */
  readonly total: number;
  /** Has the most points, and not every seat has as many. */
  readonly leading: boolean;
  /**
   * How the round went for the seat, set only while the trick that ended a
   * round is held: whether it made its bid, and the round's points.
   */
  readonly result: { readonly made: boolean; readonly points: number } | null;
}

export interface TrickPlay {
  readonly position: Position;
  readonly seat: Seat;
  readonly card: Card;
  /** The card that won the trick; never set while it is in play. */
  readonly winning: boolean;
}

/** A trick, numbered from 1 within its round. */
export interface ShownTrick {
  readonly number: number;
  /** In the order played, from the leader. */
  readonly plays: readonly TrickPlay[];
}

/** One seat's line of a completed round, in the round history. */
export interface HistoryCell {
  readonly seat: Seat;
  readonly bid: number;
  readonly won: number;
  readonly made: boolean;
  readonly points: number;
  /** Points over the game up to and including this round. */
  readonly total: number;
}

/** A completed round, in the round history. */
export interface HistoryRound {
  readonly number: number;
  readonly handSize: number;
  readonly dealer: Seat;
  readonly trump: Trump;
  readonly chooser: Seat;
  /** One for each seat, in the order of `TableModel.seats`. */
  readonly cells: readonly HistoryCell[];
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
  /** The seat to act, or null while a completed trick is held. */
  readonly toAct: SeatView | null;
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
  /** The trick in play, or the completed trick held on the table. */
  readonly trick: ShownTrick;
  /** What is held on the table, or null when the table is up to date. */
  readonly held: "trick" | "round" | null;
  /**
   * A trick is held while the viewer is already to act and cannot yet play,
   * so the hand waits for the pause to end.
   */
  readonly pausing: boolean;
  /** The completed trick before the one shown, in the round shown. */
  readonly previousTrick: ShownTrick | null;
  /** The completed rounds, oldest first. */
  readonly completed: readonly HistoryRound[];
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
export function seatAfter(seat: Seat, steps: number): Seat {
  return SEATS[(seat - 1 + steps) % 4] ?? Seat.SEAT_1;
}

/** The game's progress, in any phase that has one the table can show. */
export function progressOf(snapshot: GameSnapshot): GameProgress | undefined {
  const state = snapshot.state;
  switch (state.case) {
    case "bidding":
    case "trumpSelection":
    case "playing":
    case "finished":
      return state.value.game;
    default:
      return undefined;
  }
}

/** What each seat shows, by seat, the first being seat 1's. */
export interface SeatFacts {
  readonly dealer: Seat;
  /** Null while a completed trick is held. */
  readonly toAct: Seat | null;
  readonly bids: readonly (number | null)[];
  readonly won: readonly number[] | null;
  /** The winner of the trick held on the table. */
  readonly winner: Seat | null;
  readonly results: {
    readonly made: readonly boolean[];
    readonly points: readonly number[];
  } | null;
}

/**
 * The four seats, in the order of play from the seat at the bottom of the
 * table, which is the viewer's or the one they left.
 */
export function seatViews(
  snapshot: GameSnapshot,
  game: GameProgress,
  names: readonly (SeatName | null)[],
  facts: SeatFacts,
): SeatView[] {
  const totals = game.totals;
  const viewerSeat = snapshot.viewer?.seat ?? Seat.SEAT_UNSPECIFIED;
  const bottom = standingSeat(snapshot);
  const best = Math.max(...totals);
  const allLevel = totals.every((total) => total === best);

  return POSITIONS.map((position, steps): SeatView => {
    const seat = seatAfter(bottom, steps);
    const index = seat - 1;
    const total = totals[index] ?? 0;
    const results = facts.results;
    const kind = game.seats[index]?.kind;
    return {
      seat,
      position,
      name: names[index] ?? { name: "", ai: false },
      viewer: seat === viewerSeat,
      ai: kind?.case === "ai" ? kind.value : null,
      dealer: seat === facts.dealer,
      toAct: seat === facts.toAct,
      wonTrick: seat === facts.winner,
      bid: facts.bids[index] ?? null,
      won: facts.won ? (facts.won[index] ?? 0) : null,
      total,
      leading: !allLevel && total === best,
      result: results
        ? {
            made: results.made[index] ?? false,
            points: results.points[index] ?? 0,
          }
        : null,
    };
  });
}

function positionIn(seats: readonly SeatView[], seat: Seat): Position {
  return seats.find((each) => each.seat === seat)?.position ?? "bottom";
}

/** A completed trick as the table shows it, its winning card marked. */
export function completedTrick(
  seats: readonly SeatView[],
  number: number,
  trick: Trick,
): ShownTrick {
  const plays: TrickPlay[] = [];
  for (let steps = 0; steps < 4; steps++) {
    const seat = seatAfter(trick.leader, steps);
    const card = trick.cards[seat - 1];
    if (!card) continue;
    plays.push({
      seat,
      position: positionIn(seats, seat),
      card,
      winning: seat === trick.winner,
    });
  }
  return { number, plays };
}

/**
 * The completed rounds of a game, each with every seat's line in the order
 * of `seats`. A seat's running total adds up its points round by round.
 */
export function historyOf(
  game: GameProgress,
  seats: readonly SeatView[],
): HistoryRound[] {
  const totals = [0, 0, 0, 0];
  return game.completed.map((result, i): HistoryRound => {
    result.scores.forEach((points, index) => {
      totals[index] = (totals[index] ?? 0) + points;
    });
    return {
      number: i + 1,
      handSize: result.handSize,
      dealer: result.dealer,
      trump: result.trump,
      chooser: result.trumpChooser,
      cells: seats.map(({ seat }): HistoryCell => {
        const index = seat - 1;
        return {
          seat,
          bid: result.bids[index] ?? 0,
          won: result.tricks[index] ?? 0,
          made: result.made[index] ?? false,
          points: result.scores[index] ?? 0,
          total: totals[index] ?? 0,
        };
      }),
    };
  });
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
  /** The round's most recent completed trick, during play. */
  readonly lastDone: Trick | null;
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
        lastDone: null,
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
        lastDone: null,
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
        lastDone: state.value.tricks.at(-1) ?? null,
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
  const viewerSeat = snapshot.viewer?.seat ?? Seat.SEAT_UNSPECIFIED;

  const seats = seatViews(snapshot, p.game, names, {
    dealer: round.dealer,
    toAct: round.toAct,
    bids: p.bids,
    won: p.won,
    winner: null,
    results: null,
  });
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
        return {
          seat,
          position: positionIn(seats, seat),
          card,
          winning: false,
        };
      }),
    },
    held: null,
    pausing: false,
    previousTrick: p.lastDone
      ? completedTrick(seats, p.trick.number - 1, p.lastDone)
      : null,
    completed: historyOf(p.game, seats),
  };
}
