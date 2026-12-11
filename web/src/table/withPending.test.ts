import { describe, expect, it } from "vitest";
import { Seat, Trump, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  biddingGame,
  card,
  cards,
  playingGame,
  trumpGame,
} from "../test/gameSnapshots";
import { tableModel, type TableModel } from "./tableModel";
import { withPending } from "./withPending";

const NAMES = ["Sam", "Bruno", "Kim", "Dario"].map((name) => ({
  name,
  ai: false,
}));

function model(snapshot: GameSnapshot): TableModel {
  const made = tableModel(snapshot, NAMES);
  if (!made) throw new Error("no table");
  return made;
}

describe("withPending", () => {
  it("returns the table as it is when no move is pending", () => {
    const table = model(biddingGame({ viewer: Seat.SEAT_1 }));
    expect(withPending(table, null)).toBe(table);
  });

  it("lays nothing over a table the viewer has no seat at", () => {
    const table = model(biddingGame({}));
    expect(withPending(table, { kind: "bid", tricks: 2 })).toBe(table);
  });

  it("puts a bid on the viewer's seat and in the count, and moves the turn to nobody else", () => {
    const table = model(
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        handSize: 5,
        bids: [[Seat.SEAT_4, 1]],
      }),
    );
    const laid = withPending(table, { kind: "bid", tricks: 3 });

    expect(laid.viewer?.bid).toBe(3);
    expect(laid.seats.map((seat) => seat.bid)).toEqual([3, null, null, 1]);
    expect(laid.bidsMade).toBe(4);
    expect(laid.toAct?.seat).toBe(Seat.SEAT_1);
    expect(laid.toAct?.bid).toBe(3);
    expect(laid.phase).toBe("bidding");
    // The game it was laid over is unchanged.
    expect(table.viewer?.bid).toBeNull();
    expect(table.bidsMade).toBe(1);
  });

  it("names a chosen trump, and leaves the phase and the turn alone", () => {
    const table = model(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    const laid = withPending(table, { kind: "trump", trump: Trump.SPADES });

    expect(laid.trump).toBe(Trump.SPADES);
    expect(laid.phase).toBe("trump");
    expect(laid.toAct).toBe(table.toAct);
    expect(table.trump).toBeNull();
  });

  it("moves a card from the hand to the trick at the viewer's seat, and works out nothing more", () => {
    const table = model(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        leader: Seat.SEAT_2,
        hand: cards("4S 9H 3C"),
        plays: cards("10H QH 2H"),
        playable: cards("9H"),
        tricksWon: [0, 1, 0, 0],
      }),
    );
    const laid = withPending(table, { kind: "card", card: card("9H") });

    expect(laid.hand).toEqual(cards("4S 3C"));
    expect(laid.trick.plays.map((play) => play.card)).toEqual(
      cards("10H QH 2H 9H"),
    );
    expect(laid.trick.plays.at(-1)).toMatchObject({
      seat: Seat.SEAT_1,
      position: "bottom",
    });
    expect(laid.playable).toBeNull();
    // A fourth card completes the trick, and who wins it is the server's to say.
    expect(laid.trick.number).toBe(table.trick.number);
    expect(laid.seats.map((seat) => seat.won)).toEqual([0, 1, 0, 0]);
    expect(laid.toAct).toBe(table.toAct);
    expect(table.hand).toEqual(cards("4S 9H 3C"));
  });
});
