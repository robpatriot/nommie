import type { Occupant } from "../gen/nommie/v1/game_pb";

/** How a seat's player is named on screen. */
export interface SeatName {
  readonly name: string;
  /** An AI player plays the seat, and is marked as one. */
  readonly ai: boolean;
  /**
   * The display name of the person an AI is playing for, since they left
   * the seat, numbered if someone at the table has that name. Unset for
   * anyone else.
   */
  readonly standsInFor?: string;
}

/** The words the names are made of, from the message files. */
export interface NameWords {
  /** One of several of a name at one table, with its number. */
  readonly repeated: (name: string, count: number) => string;
}

/** Two names a reader takes for one have the same key. */
function keyOf(name: string): string {
  return name.normalize("NFC").toLowerCase();
}

/**
 * The name shown for each of the four seats, the first being seat 1. It is
 * the one source of every seat's name, so that names at one table never
 * match, without regard to case. A free seat has no name.
 *
 * People who share a name are all numbered, in seat order. Anyone may take
 * any name, even during a game, so a name left bare would seem to be the
 * real one's when it may be the copy's. An AI player, named by the name the
 * server drew for its seat, is marked as one and passes for nobody: it is
 * numbered when its name is taken and never causes a person to be. The
 * people AI players stand in for come last, and change no name at the table.
 */
export function seatNames(
  seats: readonly (Occupant | undefined)[],
  words: NameWords,
): (SeatName | null)[] {
  const people = new Map<string, number>();
  for (const seat of seats) {
    if (seat?.kind.case !== "human") continue;
    const key = keyOf(seat.kind.value.displayName);
    people.set(key, (people.get(key) ?? 0) + 1);
  }

  // Every name that stays as it is is taken before any is numbered, so that
  // numbering never makes a name someone at the table has.
  const used = new Set(people.keys());
  const aiKeeps = seats.map((seat) => {
    if (seat?.kind.case !== "ai") return false;
    const key = keyOf(seat.kind.value.displayName);
    if (used.has(key)) return false;
    used.add(key);
    return true;
  });

  const numbered = (name: string, from: number): string => {
    let count = from;
    let result = words.repeated(name, count);
    while (used.has(keyOf(result))) {
      count++;
      result = words.repeated(name, count);
    }
    used.add(keyOf(result));
    return result;
  };

  const named = seats.map((seat): SeatName | null => {
    if (seat?.kind.case !== "human") return null;
    const name = seat.kind.value.displayName;
    const shared = (people.get(keyOf(name)) ?? 0) > 1;
    return { name: shared ? numbered(name, 1) : name, ai: false };
  });
  seats.forEach((seat, index) => {
    if (seat?.kind.case !== "ai") return;
    const name = seat.kind.value.displayName;
    named[index] = {
      name: aiKeeps[index] ? name : numbered(name, 2),
      ai: true,
    };
  });
  seats.forEach((seat, index) => {
    const own = named[index];
    if (seat?.kind.case !== "ai" || !seat.kind.value.original || !own) return;
    const name = seat.kind.value.original.displayName;
    const taken = used.has(keyOf(name));
    if (!taken) used.add(keyOf(name));
    named[index] = { ...own, standsInFor: taken ? numbered(name, 2) : name };
  });
  return named;
}
