import {
  BidReason,
  Seat,
  Trump,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import type { Move } from "../live/pendingMove";
import {
  ai,
  biddingGame,
  card,
  cards,
  human,
  playingGame,
  trumpGame,
} from "../test/gameSnapshots";

const THIRTEEN = cards("2S 7S 9S QS AS 3H 10H KH 4C 8C JC 5D 9D");

/** The situations the gallery can show, each under an id for its address. */
export const FIXTURES: readonly {
  readonly id: string;
  readonly game: GameSnapshot;
  /** A move the viewer has made and the server has not yet shown. */
  readonly pending?: Move;
}[] = [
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
      seats: [ai(), human(2, "Ada"), ai(), ai()],
      hand: cards("2S 9S AH 3C"),
      toAct: Seat.SEAT_4,
      dealer: Seat.SEAT_3,
      round: 10,
    }),
  },
];
