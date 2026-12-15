import type { FinishedSeat } from "../gen/nommie/v1/lobby_pb";
import type { SeatName } from "../table/seatNames";

/** One seat of a finished game as its row lists it. */
export interface RankedSeat {
  /** The seat's index, 0 being seat 1. */
  readonly index: number;
  readonly seat: FinishedSeat;
  readonly name: SeatName | null;
  /** Marked as a winner: it won, and not every seat did. */
  readonly winner: boolean;
}

/**
 * The seats by score, highest first, seats level on score in seat order.
 * `names` are the seats' names in seat order. Every seat a winner says no
 * more than none, so nobody is marked then.
 */
export function ranked(
  seats: readonly FinishedSeat[],
  names: readonly (SeatName | null)[],
): RankedSeat[] {
  const winners = seats.filter((seat) => seat.won).length;
  const marking = winners > 0 && winners < seats.length;
  return seats
    .map((seat, index) => ({
      index,
      seat,
      name: names[index] ?? null,
      winner: marking && seat.won,
    }))
    .sort((a, b) => b.seat.score - a.seat.score || a.index - b.index);
}
