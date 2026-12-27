// What happened between two tables shown one after the other, for a page to
// say aloud. The server sends states and never events, so it is read from
// the difference.

import { Seat, type Card, type Trump } from "../gen/nommie/v1/game_pb";
import type { SeatView, ShownTrick, TableModel } from "./tableModel";

/** Something that happened at the table. Seats are given by name. */
export type TableMove =
  | { readonly kind: "bid"; readonly name: string; readonly tricks: number }
  | { readonly kind: "trump"; readonly trump: Trump }
  | { readonly kind: "card"; readonly name: string; readonly card: Card }
  | {
      readonly kind: "trickWon";
      readonly name: string;
      readonly viewer: boolean;
    }
  | { readonly kind: "roundOver"; readonly round: number };

/** Where a table stands before anything has happened in its round. */
interface Standing {
  readonly bid: ReadonlySet<Seat>;
  readonly trumpKnown: boolean;
  readonly viewerChoosing: boolean;
  readonly trick: number;
  readonly played: number;
  readonly trickDone: boolean;
}

const ROUND_START: Standing = {
  bid: new Set(),
  trumpKnown: false,
  viewerChoosing: false,
  trick: 1,
  played: 0,
  trickDone: false,
};

/**
 * What happened from `before` to `after`, in order. The viewer's own bids
 * and cards are left out, as they made them, and so are trumps they were
 * choosing. A table that has moved on by more than one trick gives nothing:
 * the page shows none of what was missed. Pure.
 */
export function movesBetween(
  before: TableModel,
  after: TableModel,
): TableMove[] {
  if (after.round === before.round) return within(standingOf(before), after);
  const inLastTrick =
    before.phase === "playing" && before.trick.number === before.handSize;
  if (after.round !== before.round + 1 || !inLastTrick) return [];
  const moves = movesOfRound(after);
  return before.held === "round"
    ? moves
    : [{ kind: "roundOver", round: before.round }, ...moves];
}

/** What has happened so far in the round a table shows, in order. */
export function movesOfRound(after: TableModel): TableMove[] {
  return within(ROUND_START, after);
}

function standingOf(model: TableModel): Standing {
  return {
    bid: new Set(
      model.seats.filter((each) => each.bid !== null).map((each) => each.seat),
    ),
    trumpKnown: model.trump !== null,
    viewerChoosing: model.trumpChoices !== null,
    trick: model.trick.number,
    played: model.trick.plays.length,
    trickDone: model.held !== null,
  };
}

function within(from: Standing, after: TableModel): TableMove[] {
  const steps = after.trick.number - from.trick;
  if (steps < 0 || steps > 1) return [];

  const moves: TableMove[] = [];
  for (const seat of inBiddingOrder(after.seats)) {
    if (seat.bid !== null && !from.bid.has(seat.seat) && !seat.viewer) {
      moves.push({ kind: "bid", name: seat.name.name, tricks: seat.bid });
    }
  }
  if (after.trump !== null && !from.trumpKnown && !from.viewerChoosing) {
    moves.push({ kind: "trump", trump: after.trump });
  }

  const trick = (shown: ShownTrick, played: number, done: boolean) => {
    for (const play of shown.plays.slice(played)) {
      const seat = after.seats.find((each) => each.seat === play.seat);
      if (seat && !seat.viewer) {
        moves.push({ kind: "card", name: seat.name.name, card: play.card });
      }
    }
    const winner = done && shown.plays.find((play) => play.winning)?.seat;
    const seat = after.seats.find((each) => each.seat === winner);
    if (seat) {
      moves.push({
        kind: "trickWon",
        name: seat.name.name,
        viewer: seat.viewer,
      });
    }
  };

  let played = from.played;
  let spoken = from.trickDone;
  if (steps === 1) {
    if (!spoken && after.previousTrick) {
      trick(after.previousTrick, played, true);
    }
    played = 0;
    spoken = false;
  }
  if (!spoken) trick(after.trick, played, after.held !== null);
  if (after.held === "round" && !spoken) {
    moves.push({ kind: "roundOver", round: after.round });
  }
  return moves;
}

/** The seats, which are in the order of play, from the one after the dealer. */
function inBiddingOrder(seats: readonly SeatView[]): SeatView[] {
  const first = seats.findIndex((each) => each.dealer) + 1;
  return [...seats.slice(first), ...seats.slice(0, first)];
}
