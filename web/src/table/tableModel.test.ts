import { describe, expect, it } from "vitest";
import { Seat, Trump, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  biddingGame,
  cards,
  playingGame,
  trumpGame,
} from "../test/gameSnapshots";
import { tableModel, type TableModel } from "./tableModel";

const NAMES = ["Sam", "Bruno", "Kim", "Dario"].map((name) => ({
  name,
  ai: false,
}));

function model(snapshot: GameSnapshot): TableModel {
  const result = tableModel(snapshot, NAMES);
  if (!result) throw new Error("the table does not show this game");
  return result;
}

const byPosition = (m: TableModel) =>
  Object.fromEntries(m.seats.map((seat) => [seat.position, seat.name.name]));

describe("tableModel", () => {
  it("puts the viewer's seat at the bottom, and the rest in the order of play", () => {
    expect(byPosition(model(biddingGame({ viewer: Seat.SEAT_3 })))).toEqual({
      bottom: "Kim",
      left: "Dario",
      top: "Sam",
      right: "Bruno",
    });
  });

  it("stands a spectator at seat 1", () => {
    expect(byPosition(model(biddingGame())).bottom).toBe("Sam");
  });

  it("stands someone who left at the seat they left", () => {
    expect(
      byPosition(model(biddingGame({ awayFrom: Seat.SEAT_2 }))).bottom,
    ).toBe("Bruno");
  });

  it("gives a hand only to someone playing a seat", () => {
    expect(model(biddingGame({ viewer: Seat.SEAT_1, hand: [] })).hand).toEqual(
      [],
    );
    expect(model(biddingGame()).hand).toBeNull();
    expect(model(biddingGame({ awayFrom: Seat.SEAT_1 })).hand).toBeNull();
  });

  it("shows only this round's bids, and none for seats yet to bid", () => {
    const m = model(
      biddingGame({
        viewer: Seat.SEAT_1,
        bids: [
          [Seat.SEAT_2, 3],
          [Seat.SEAT_3, 0],
        ],
      }),
    );
    expect(m.seats.map((seat) => seat.bid)).toEqual([null, 3, 0, null]);
    expect(m.bidsMade).toBe(3);
  });

  it("shows tricks won only once play has started", () => {
    expect(model(trumpGame()).seats.map((seat) => seat.won)).toEqual([
      null,
      null,
      null,
      null,
    ]);
    expect(
      model(playingGame({ tricksWon: [1, 0, 2, 0] })).seats.map(
        (seat) => seat.won,
      ),
    ).toEqual([1, 0, 2, 0]);
  });

  it("marks the dealer, the seat to act and the viewer", () => {
    const m = model(
      biddingGame({
        viewer: Seat.SEAT_2,
        dealer: Seat.SEAT_3,
        toAct: Seat.SEAT_4,
      }),
    );
    const find = (seat: Seat) => m.seats.find((each) => each.seat === seat);
    expect(find(Seat.SEAT_3)?.dealer).toBe(true);
    expect(m.toAct?.seat).toBe(Seat.SEAT_4);
    expect(find(Seat.SEAT_2)?.viewer).toBe(true);
    expect(m.seats.filter((seat) => seat.viewer)).toHaveLength(1);
  });

  it("takes the trick's players from its leader round", () => {
    const m = model(
      playingGame({
        viewer: Seat.SEAT_1,
        leader: Seat.SEAT_4,
        plays: cards("2H 9H"),
        tricksDone: 2,
      }),
    );
    expect(m.trick.number).toBe(3);
    expect(m.trick.plays.map((play) => [play.seat, play.position])).toEqual([
      [Seat.SEAT_4, "right"],
      [Seat.SEAT_1, "bottom"],
    ]);
  });

  it("gives the cards that may be played only when the server lists them", () => {
    expect(model(playingGame({ viewer: Seat.SEAT_1 })).playable).toBeNull();
    expect(
      model(playingGame({ viewer: Seat.SEAT_1, playable: cards("2H") }))
        .playable,
    ).toEqual(cards("2H"));
  });

  it("highlights the seats with the most points, unless all are level", () => {
    expect(
      model(biddingGame({ totals: [10, 30, 30, 5] })).seats.map(
        (seat) => seat.leading,
      ),
    ).toEqual([false, true, true, false]);
    expect(
      model(biddingGame({ totals: [12, 12, 12, 12] })).seats.some(
        (seat) => seat.leading,
      ),
    ).toBe(false);
  });

  it("has no trump until one is chosen", () => {
    expect(model(trumpGame()).trump).toBeNull();
    expect(model(playingGame({ trump: Trump.NONE })).trump).toBe(Trump.NONE);
  });
});
