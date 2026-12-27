import { create } from "@bufbuild/protobuf";
import type { CSSProperties } from "react";
import { CardSchema, Rank, Suit } from "../gen/nommie/v1/game_pb";
import { PlayingCard } from "../table/PlayingCard";
import styles from "./DealtHands.module.css";

/** The hands from the bottom clockwise, each from its left. */
const HANDS = [
  {
    side: "bottom",
    cards: [
      { rank: Rank.TEN, suit: Suit.SPADES },
      { rank: Rank.JACK, suit: Suit.HEARTS },
      { rank: Rank.QUEEN, suit: Suit.SPADES },
      { rank: Rank.KING, suit: Suit.DIAMONDS },
      { rank: Rank.ACE, suit: Suit.SPADES },
    ],
  },
  {
    side: "left",
    cards: [
      { rank: Rank.THREE, suit: Suit.CLUBS },
      { rank: Rank.SEVEN, suit: Suit.DIAMONDS },
      { rank: Rank.NINE, suit: Suit.CLUBS },
      { rank: Rank.JACK, suit: Suit.DIAMONDS },
      { rank: Rank.QUEEN, suit: Suit.CLUBS },
    ],
  },
  {
    side: "top",
    cards: [
      { rank: Rank.TWO, suit: Suit.HEARTS },
      { rank: Rank.FIVE, suit: Suit.SPADES },
      { rank: Rank.EIGHT, suit: Suit.HEARTS },
      { rank: Rank.TEN, suit: Suit.CLUBS },
      { rank: Rank.KING, suit: Suit.HEARTS },
    ],
  },
  {
    side: "right",
    cards: [
      { rank: Rank.FOUR, suit: Suit.DIAMONDS },
      { rank: Rank.SIX, suit: Suit.CLUBS },
      { rank: Rank.NINE, suit: Suit.SPADES },
      { rank: Rank.QUEEN, suit: Suit.DIAMONDS },
      { rank: Rank.ACE, suit: Suit.CLUBS },
    ],
  },
] as const;

/**
 * Four hands fanned at the sides of the page, dealt from its middle as it
 * opens. They are decoration: nothing in them can be pressed or focused,
 * and assistive technology skips them.
 */
export function DealtHands() {
  return (
    <div className={styles.hands} inert aria-hidden="true">
      {HANDS.map(({ side, cards }, hand) => (
        <div key={side} className={styles.hand} data-side={side}>
          {cards.map((card, index) => (
            <div
              key={index}
              className={styles.place}
              style={
                {
                  "--from-middle": index - 2,
                  "--dealt-before": index * HANDS.length + hand,
                } as CSSProperties
              }
            >
              <PlayingCard
                card={create(CardSchema, card)}
                style={{ inset: 0 }}
              />
            </div>
          ))}
        </div>
      ))}
    </div>
  );
}
