import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { FinishedSeatSchema } from "../gen/nommie/v1/lobby_pb";
import type { SeatName } from "../table/seatNames";
import { ranked } from "./historyModel";

const seat = (score: number, won = false) =>
  create(FinishedSeatSchema, { score, won });
const name = (text: string, ai = false): SeatName => ({ name: text, ai });
const NAMES = [name("A"), name("B"), name("C"), name("D")];

describe("ranked", () => {
  it("lists the seats by score, highest first", () => {
    const result = ranked([seat(10), seat(40), seat(20), seat(30)], NAMES);
    expect(result.map((each) => each.index)).toEqual([1, 3, 2, 0]);
    expect(result.map((each) => each.seat.score)).toEqual([40, 30, 20, 10]);
  });

  it("lists seats level on score in seat order", () => {
    const result = ranked([seat(20), seat(30), seat(20), seat(30)], NAMES);
    expect(result.map((each) => each.index)).toEqual([1, 3, 0, 2]);
  });

  it("gives each seat the name of its own place, not of its rank", () => {
    const names = [name("A"), name("B", true), null, name("D")];
    const result = ranked([seat(10), seat(40), seat(20), seat(30)], names);
    expect(result.map((each) => each.name)).toEqual([
      names[1],
      names[3],
      names[2],
      names[0],
    ]);
  });

  it("marks every seat that won when not all did", () => {
    const result = ranked(
      [seat(40, true), seat(40, true), seat(20), seat(10, true)],
      NAMES,
    );
    expect(
      result.filter((each) => each.winner).map((each) => each.index),
    ).toEqual([0, 1, 3]);
  });

  it("marks no seat when all four won", () => {
    const result = ranked(
      [seat(1, true), seat(2, true), seat(3, true), seat(4, true)],
      NAMES,
    );
    expect(result.every((each) => !each.winner)).toBe(true);
  });
});
