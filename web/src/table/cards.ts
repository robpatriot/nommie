import { Suit, Trump, type Card } from "../gen/nommie/v1/game_pb";
import type { HandRows, HandSuit, Segment, SuitCounts } from "./handRows";

/** The layout's name for each of the API's suits. */
export function handSuit(suit: Suit): HandSuit {
  switch (suit) {
    case Suit.CLUBS:
      return "clubs";
    case Suit.DIAMONDS:
      return "diamonds";
    case Suit.HEARTS:
      return "hearts";
    default:
      return "spades";
  }
}

/** The suit a trump names, or null for no trumps. */
export function trumpSuit(trump: Trump): HandSuit | null {
  switch (trump) {
    case Trump.CLUBS:
      return "clubs";
    case Trump.DIAMONDS:
      return "diamonds";
    case Trump.HEARTS:
      return "hearts";
    case Trump.SPADES:
      return "spades";
    default:
      return null;
  }
}

export function sameCard(a: Card, b: Card): boolean {
  return a.suit === b.suit && a.rank === b.rank;
}

/** A key that names a card uniquely, for React's lists. */
export function cardKey(card: Card): string {
  return `${String(card.suit)}-${String(card.rank)}`;
}

export function suitCounts(hand: readonly Card[]): SuitCounts {
  const counts = { spades: 0, hearts: 0, clubs: 0, diamonds: 0 };
  for (const card of hand) {
    counts[handSuit(card.suit)]++;
  }
  return counts;
}

/**
 * The cards of a row, as its segments name them. A segment counts a suit's
 * cards from its lowest, so each suit is taken in ascending rank.
 */
export function cardsOfRow(
  hand: readonly Card[],
  row: readonly Segment[],
): Card[] {
  return row.flatMap((segment) =>
    hand
      .filter((card) => handSuit(card.suit) === segment.suit)
      .sort((a, b) => a.rank - b.rank)
      .slice(segment.start, segment.start + segment.count),
  );
}

/** The cards of both rows of a split. */
export function cardsOfRows(
  hand: readonly Card[],
  rows: HandRows,
): [Card[], Card[]] {
  return [cardsOfRow(hand, rows.top), cardsOfRow(hand, rows.bottom)];
}
