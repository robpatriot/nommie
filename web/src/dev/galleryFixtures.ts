import {
  BidReason,
  Seat,
  Trump,
  type GameSnapshot,
  type RoundResult,
} from "../gen/nommie/v1/game_pb";
import type { Hold } from "../live/display";
import type { Move } from "../live/pendingMove";
import {
  ai,
  biddingGame,
  card,
  cards,
  human,
  playingGame,
  roundResult,
  trumpGame,
  type TrickSpec,
} from "../test/gameSnapshots";

const THIRTEEN = cards("2S 7S 9S QS AS 3H 10H KH 4C 8C JC 5D 9D");

const SEATS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4] as const;
const TRUMPS = [
  Trump.HEARTS,
  Trump.SPADES,
  Trump.NONE,
  Trump.CLUBS,
  Trump.DIAMONDS,
];
const HAND_SIZES = [
  13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 2, 2, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11,
  12, 13,
];

/**
 * `count` completed rounds with made-up bids and tricks, stated as the
 * server would state them, and the totals they add up to.
 */
function rounds(count: number): { completed: RoundResult[]; totals: number[] } {
  const totals = [0, 0, 0, 0];
  const completed = Array.from({ length: count }, (_, i) => {
    const handSize = HAND_SIZES[i] ?? 13;
    const bids = SEATS.map((_, s) => (i + s * 3) % Math.min(handSize, 4));
    // Each seat but the last wins its bid or one off; the last the rest.
    const tricks = bids.map((bid, s) => ((i + s) % 3 === 0 ? bid + 1 : bid));
    tricks[3] = Math.max(
      handSize - (tricks[0] ?? 0) - (tricks[1] ?? 0) - (tricks[2] ?? 0),
      0,
    );
    const made = bids.map((bid, s) => tricks[s] === bid);
    const scores = tricks.map((won, s) => won + (made[s] ? 10 : 0));
    scores.forEach((points, s) => {
      totals[s] = (totals[s] ?? 0) + points;
    });
    const chooser = bids.indexOf(Math.max(...bids));
    return roundResult({
      dealer: SEATS[i % 4],
      bids,
      trump: TRUMPS[i % TRUMPS.length],
      tricks,
      scores,
      handSize,
      trumpChooser: SEATS[chooser],
      made,
    });
  });
  return { completed, totals };
}

const THREE_ROUNDS = rounds(3);
const MANY_ROUNDS = rounds(26);

/** Round 9's first two tricks, of five. */
const ROUND_NINE_TRICKS: readonly TrickSpec[] = [
  { leader: Seat.SEAT_1, cards: cards("KC 2C 5C 9C"), winner: Seat.SEAT_1 },
  { leader: Seat.SEAT_1, cards: cards("3D 6D QD 8S"), winner: Seat.SEAT_4 },
];

/** Round 3's first ten tricks, of eleven, with every play left blank. */
const ROUND_THREE_TRICKS: readonly TrickSpec[] = Array.from(
  { length: 10 },
  (_, i): TrickSpec => ({
    leader: SEATS[i % 4] ?? Seat.SEAT_1,
    cards:
      i === 9
        ? cards("JD QS KD JC")
        : cards(
            `${String(i + 2)}C ${String(i + 2)}D ${String(i + 2)}H ${String(i + 2)}S`,
          ),
    winner: SEATS[(i + 2) % 4] ?? Seat.SEAT_1,
  }),
);

/** The trick held between tricks: round 9's third, which Kim won. */
const TRICK_HOLD_BEFORE = playingGame({
  viewer: Seat.SEAT_1,
  round: 9,
  hand: cards("4S JS 9H"),
  handSize: 5,
  toAct: Seat.SEAT_3,
  leader: Seat.SEAT_4,
  tricks: ROUND_NINE_TRICKS,
  plays: cards("10H 3C"),
  bids: [2, 1, 0, 1],
  trump: Trump.SPADES,
  tricksWon: [1, 0, 0, 1],
  totals: [61, 70, 55, 64],
});
const TRICK_HOLD_FROM = playingGame({
  viewer: Seat.SEAT_1,
  round: 9,
  hand: cards("4S JS 9H"),
  handSize: 5,
  toAct: Seat.SEAT_3,
  leader: Seat.SEAT_3,
  tricks: [
    ...ROUND_NINE_TRICKS,
    { leader: Seat.SEAT_4, cards: cards("7D QH AH 10H"), winner: Seat.SEAT_3 },
  ],
  bids: [2, 1, 0, 1],
  trump: Trump.SPADES,
  tricksWon: [1, 0, 1, 1],
  totals: [61, 70, 55, 64],
  version: 2n,
});

/** The hold at the end of round 3, of eleven cards, with round 4 being bid. */
const ROUND_HOLD_BEFORE = playingGame({
  viewer: Seat.SEAT_1,
  round: 3,
  hand: cards("AH"),
  handSize: 11,
  toAct: Seat.SEAT_1,
  leader: Seat.SEAT_3,
  tricks: ROUND_THREE_TRICKS,
  plays: cards("QH 5H"),
  playable: cards("AH"),
  bids: [3, 4, 2, 1],
  trump: Trump.HEARTS,
  tricksWon: [2, 4, 3, 1],
  completed: rounds(2).completed,
  totals: rounds(2).totals,
});
const ROUND_HOLD_FROM = biddingGame({
  viewer: Seat.SEAT_1,
  round: 4,
  hand: cards("4S JS 2H 9H 3C KC 6D 8D QD 10D"),
  dealer: Seat.SEAT_4,
  toAct: Seat.SEAT_1,
  completed: THREE_ROUNDS.completed,
  totals: THREE_ROUNDS.totals,
  lastTrick: {
    leader: Seat.SEAT_3,
    cards: cards("AH 6H QH 5H"),
    winner: Seat.SEAT_1,
  },
  version: 2n,
});

/** The situations the gallery can show, each under an id for its address. */
export const FIXTURES: readonly {
  readonly id: string;
  /** The game, or during a hold the latest snapshot. */
  readonly game: GameSnapshot;
  /** A move the viewer has made and the server has not yet shown. */
  readonly pending?: Move;
  /** A completed trick held on the table. */
  readonly hold?: Hold;
  /** Shows the round history's sheet alone, in place of the table. */
  readonly history?: boolean;
}[] = [
  {
    id: "trick-hold",
    game: TRICK_HOLD_FROM,
    hold: { kind: "trick", from: TRICK_HOLD_FROM, before: TRICK_HOLD_BEFORE },
  },
  {
    id: "round-hold",
    game: ROUND_HOLD_FROM,
    hold: { kind: "round", from: ROUND_HOLD_FROM, before: ROUND_HOLD_BEFORE },
  },
  {
    id: "last-trick",
    game: TRICK_HOLD_BEFORE,
  },
  {
    id: "history-none",
    game: biddingGame({ viewer: Seat.SEAT_1, hand: THIRTEEN }),
    history: true,
  },
  {
    id: "history-few",
    game: biddingGame({
      viewer: Seat.SEAT_1,
      round: 4,
      hand: cards("4S JS 2H 9H 3C KC 6D 8D QD 10D"),
      completed: THREE_ROUNDS.completed,
      totals: THREE_ROUNDS.totals,
    }),
    history: true,
  },
  {
    id: "history-many",
    game: biddingGame({
      viewer: Seat.SEAT_3,
      seats: [
        human(1, "Maximiliana Fitzgerald-Okonkwo"),
        ai("Sam"),
        human(3, "Sam"),
        human(4, "Sam"),
      ],
      round: 26,
      hand: THIRTEEN,
      completed: MANY_ROUNDS.completed.slice(0, 25),
      totals: rounds(25).totals,
    }),
    history: true,
  },
  {
    id: "bidding-13",
    game: biddingGame({
      viewer: Seat.SEAT_1,
      hand: THIRTEEN,
      dealer: Seat.SEAT_1,
      toAct: Seat.SEAT_3,
      bids: [[Seat.SEAT_2, 4]],
    }),
  },
  {
    id: "bidding-your-turn",
    game: biddingGame({
      viewer: Seat.SEAT_1,
      round: 4,
      hand: cards("4S JS 2H 9H 3C KC 6D 8D QD 10D"),
      dealer: Seat.SEAT_4,
      toAct: Seat.SEAT_1,
      totals: [24, 31, 12, 18],
    }),
  },
  {
    id: "bidding-dealer",
    game: biddingGame({
      viewer: Seat.SEAT_1,
      round: 7,
      hand: cards("4S JS 2H 9H 3C KC 6D"),
      dealer: Seat.SEAT_1,
      toAct: Seat.SEAT_1,
      bids: [
        [Seat.SEAT_2, 2],
        [Seat.SEAT_3, 1],
        [Seat.SEAT_4, 1],
      ],
      refused: { 3: BidReason.DEALER_SUM },
      totals: [40, 52, 33, 47],
    }),
  },
  {
    id: "trump-your-turn",
    game: trumpGame({
      viewer: Seat.SEAT_1,
      round: 6,
      hand: cards("4S JS 2H 9H 3C KC 6D 8D"),
      toAct: Seat.SEAT_1,
      bids: [4, 1, 2, 0],
      totals: [40, 52, 33, 47],
    }),
  },
  {
    id: "trump",
    game: trumpGame({
      viewer: Seat.SEAT_1,
      round: 6,
      hand: cards("4S JS 2H 9H 3C KC 6D 8D"),
      toAct: Seat.SEAT_3,
      bids: [1, 4, 2, 0],
      totals: [40, 52, 33, 47],
    }),
  },
  {
    id: "playing-your-turn",
    game: playingGame({
      viewer: Seat.SEAT_1,
      round: 9,
      hand: cards("4S JS 9H 3C"),
      handSize: 5,
      toAct: Seat.SEAT_1,
      leader: Seat.SEAT_2,
      tricksDone: 1,
      plays: cards("10H QH 2H"),
      playable: cards("9H"),
      bids: [2, 1, 0, 1],
      trump: Trump.SPADES,
      tricksWon: [0, 1, 0, 0],
      totals: [61, 70, 55, 64],
    }),
  },
  {
    id: "playing-any-card",
    game: playingGame({
      viewer: Seat.SEAT_1,
      round: 9,
      hand: cards("4S JS 9H 3C"),
      handSize: 5,
      toAct: Seat.SEAT_1,
      leader: Seat.SEAT_1,
      tricksDone: 1,
      playable: cards("4S JS 9H 3C"),
      bids: [2, 1, 0, 1],
      trump: Trump.SPADES,
      tricksWon: [0, 1, 0, 0],
      totals: [61, 70, 55, 64],
    }),
  },
  {
    id: "playing-card-pending",
    game: playingGame({
      viewer: Seat.SEAT_1,
      round: 9,
      hand: cards("4S JS 9H 3C"),
      handSize: 5,
      toAct: Seat.SEAT_1,
      leader: Seat.SEAT_2,
      tricksDone: 1,
      plays: cards("10H QH 2H"),
      playable: cards("9H"),
      bids: [2, 1, 0, 1],
      trump: Trump.SPADES,
      tricksWon: [0, 1, 0, 0],
      totals: [61, 70, 55, 64],
    }),
    pending: { kind: "card", card: card("9H") },
  },
  {
    id: "spectator",
    game: playingGame({
      round: 3,
      handSize: 11,
      toAct: Seat.SEAT_4,
      leader: Seat.SEAT_2,
      tricksDone: 4,
      plays: cards("7C 2C"),
      bids: [3, 4, 2, 1],
      tricksWon: [1, 2, 0, 1],
      totals: [12, 20, 18, 9],
    }),
  },
  {
    id: "last-card",
    game: playingGame({
      viewer: Seat.SEAT_1,
      round: 11,
      hand: cards("QS"),
      handSize: 3,
      toAct: Seat.SEAT_2,
      leader: Seat.SEAT_1,
      tricksDone: 2,
      plays: cards("KS"),
      bids: [1, 1, 0, 0],
      tricksWon: [1, 1, 0, 0],
    }),
  },
  {
    id: "long-names",
    game: biddingGame({
      viewer: Seat.SEAT_3,
      seats: [
        human(1, "Maximiliana Fitzgerald-Okonkwo"),
        ai("Sam"),
        human(3, "Sam"),
        human(4, "Sam"),
      ],
      hand: THIRTEEN,
      toAct: Seat.SEAT_2,
      dealer: Seat.SEAT_1,
    }),
  },
  {
    id: "ai-names",
    game: biddingGame({
      viewer: Seat.SEAT_2,
      seats: [
        ai(undefined, { displayName: "Ada" }),
        human(2, "Ada"),
        ai(undefined, { displayName: "Deep Thought" }),
        ai(undefined, { displayName: "ENIAC" }),
      ],
      hand: cards("2S 9S AH 3C"),
      toAct: Seat.SEAT_4,
      dealer: Seat.SEAT_3,
      round: 10,
    }),
  },
];
