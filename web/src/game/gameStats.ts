// A finished game's statistics, counted from what each completed round
// states. Nothing is worked out backwards from scores, and no rule of the
// game is applied: whether a bid was made is the server's word.

import { Seat, Trump, type GameProgress } from "../gen/nommie/v1/game_pb";

export interface SeatStats {
  readonly seat: Seat;
  readonly finalScore: number;
  readonly bidsMade: number;
  readonly accuracyPercent: number;
  readonly roundsWon: number;
  readonly totalTricks: number;
  readonly biggestRound: number;
}

export interface GameStats {
  readonly rounds: number;
  /** Seats 1 to 4, in that order. */
  readonly seats: readonly SeatStats[];
  readonly commonTrumps: readonly Trump[];
  readonly commonTrumpCount: number;
  readonly topChoosers: readonly Seat[];
  readonly topChooserCount: number;
}

const SEATS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4] as const;

/** The order in which trumps chosen equally often are listed. */
const TRUMP_ORDER = [
  Trump.SPADES,
  Trump.HEARTS,
  Trump.CLUBS,
  Trump.DIAMONDS,
  Trump.NONE,
] as const;

/** The keys counted most often, in the order given, and that count. */
function mostCounted<K>(
  order: readonly K[],
  counts: ReadonlyMap<K, number>,
): { keys: K[]; count: number } {
  const count = Math.max(0, ...counts.values());
  if (count === 0) return { keys: [], count: 0 };
  return { keys: order.filter((key) => counts.get(key) === count), count };
}

export function gameStats(game: GameProgress): GameStats {
  const rounds = game.completed.length;
  const made = [0, 0, 0, 0];
  const won = [0, 0, 0, 0];
  const tricks = [0, 0, 0, 0];
  const biggest = [-Infinity, -Infinity, -Infinity, -Infinity];
  const trumps = new Map<Trump, number>();
  const choosers = new Map<Seat, number>();

  for (const result of game.completed) {
    const scores = SEATS.map((seat) => result.scores[seat - 1] ?? 0);
    const top = Math.max(...scores);
    scores.forEach((score, index) => {
      if (result.made[index]) made[index] = (made[index] ?? 0) + 1;
      if (score > 0 && score === top) won[index] = (won[index] ?? 0) + 1;
      tricks[index] = (tricks[index] ?? 0) + (result.tricks[index] ?? 0);
      biggest[index] = Math.max(biggest[index] ?? -Infinity, score);
    });
    if (result.trump !== Trump.UNSPECIFIED) {
      trumps.set(result.trump, (trumps.get(result.trump) ?? 0) + 1);
    }
    if (result.trumpChooser !== Seat.SEAT_UNSPECIFIED) {
      choosers.set(
        result.trumpChooser,
        (choosers.get(result.trumpChooser) ?? 0) + 1,
      );
    }
  }

  const commonTrumps = mostCounted(TRUMP_ORDER, trumps);
  const topChoosers = mostCounted(SEATS, choosers);
  return {
    rounds,
    seats: SEATS.map((seat, index): SeatStats => {
      const bidsMade = made[index] ?? 0;
      return {
        seat,
        finalScore: game.totals[index] ?? 0,
        bidsMade,
        accuracyPercent:
          rounds === 0 ? 0 : Math.round((bidsMade / rounds) * 100),
        roundsWon: won[index] ?? 0,
        totalTricks: tricks[index] ?? 0,
        biggestRound: rounds === 0 ? 0 : (biggest[index] ?? 0),
      };
    }),
    commonTrumps: commonTrumps.keys,
    commonTrumpCount: commonTrumps.count,
    topChoosers: topChoosers.keys,
    topChooserCount: topChoosers.count,
  };
}
