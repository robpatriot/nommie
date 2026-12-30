import { expect, test } from "vitest";
import {
  SUITS,
  oneRow,
  splitHand,
  type Segment,
  type SuitCounts,
} from "./handRows";

const MAX_CARDS = 13;

/** Every way of holding up to MAX_CARDS cards across the four suits. */
function allHands(): SuitCounts[] {
  const result: SuitCounts[] = [];
  for (let spades = 0; spades <= MAX_CARDS; spades++) {
    for (let hearts = 0; spades + hearts <= MAX_CARDS; hearts++) {
      for (let clubs = 0; spades + hearts + clubs <= MAX_CARDS; clubs++) {
        const left = MAX_CARDS - spades - hearts - clubs;
        for (let diamonds = 0; diamonds <= left; diamonds++) {
          result.push({ spades, hearts, clubs, diamonds });
        }
      }
    }
  }
  return result;
}

/** The cards of some rows, each as its suit and its place in the suit. */
const cardsIn = (...rows: (readonly Segment[])[]): string[] =>
  rows
    .flat()
    .flatMap(({ suit, start, count }) =>
      Array.from({ length: count }, (_, i) => `${suit}${String(start + i)}`),
    )
    .sort();

// A card with no place, or with two, could not be played.
test("every card of a hand has exactly one place, in one row or in two", () => {
  const bad: string[] = [];
  for (const hand of allHands()) {
    const every = cardsIn(
      SUITS.map((suit) => ({ suit, start: 0, count: hand[suit] })),
    ).join();
    const { top, bottom } = splitHand(hand);
    if (cardsIn(oneRow(hand)).join() !== every) {
      bad.push(`one row: ${JSON.stringify(hand)}`);
    }
    if (cardsIn(top, bottom).join() !== every) {
      bad.push(`two rows: ${JSON.stringify(hand)}`);
    }
  }
  expect(bad.slice(0, 5)).toEqual([]);
});
