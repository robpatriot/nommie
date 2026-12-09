import type { Occupant } from "../gen/nommie/v1/game_pb";

/** How a seat's player is named on screen. */
export interface SeatName {
  readonly name: string;
  /** An AI player plays the seat, and is marked as one. */
  readonly ai: boolean;
}

/** The words the names are made of, from the message files. */
export interface NameWords {
  /** The placeholder name of an AI player, by seat number from 1. */
  readonly aiName: (seat: number) => string;
  /** An AI playing for a human who left. */
  readonly aiFor: (name: string) => string;
  /** The second, third or fourth of a name already at the table. */
  readonly repeated: (name: string, count: number) => string;
}

/**
 * The name shown for each of the four seats, the first being seat 1. It is
 * the one source of every seat's name, so that names at one table never
 * match: a name already used is numbered. Humans are counted before AI
 * players, then by seat, so a person's own name is never the one numbered
 * because of an AI's. An AI's placeholder name follows its seat number, so
 * it lasts the game and no two AI players share one. A free seat has no
 * name.
 */
export function seatNames(
  seats: readonly (Occupant | undefined)[],
  words: NameWords,
): (SeatName | null)[] {
  const base = seats.map((occupant, index): SeatName | null => {
    const kind = occupant?.kind;
    switch (kind?.case) {
      case "human":
        return { name: kind.value.displayName, ai: false };
      case "ai": {
        const original = kind.value.original;
        return {
          name: original
            ? words.aiFor(original.displayName)
            : words.aiName(index + 1),
          ai: true,
        };
      }
      default:
        return null;
    }
  });

  // Every name that stays as it is is taken first, so that numbering a
  // repeated name never takes a name someone at the table has.
  const named = [...base];
  const used = new Set<string>();
  const repeated: number[] = [];
  const order = base
    .map((each, index) => ({ each, index }))
    .sort((a, b) => Number(a.each?.ai ?? false) - Number(b.each?.ai ?? false));
  for (const { each, index } of order) {
    if (!each) continue;
    if (used.has(each.name)) {
      repeated.push(index);
    } else {
      used.add(each.name);
    }
  }
  for (const index of repeated) {
    const each = base[index];
    if (!each) continue;
    let count = 2;
    let name = words.repeated(each.name, count);
    while (used.has(name)) {
      count++;
      name = words.repeated(each.name, count);
    }
    used.add(name);
    named[index] = { ...each, name };
  }
  return named;
}
