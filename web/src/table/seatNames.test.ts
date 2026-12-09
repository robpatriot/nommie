import { describe, expect, it } from "vitest";
import { ai, human } from "../test/gameSnapshots";
import { seatNames, type NameWords } from "./seatNames";

const WORDS: NameWords = {
  aiName: (seat) => ["Ada", "Bruno", "Clara", "Dario"][seat - 1] ?? "",
  aiFor: (name) => `AI for ${name}`,
  repeated: (name, count) => `${name} (${String(count)})`,
};

const names = (...seats: Parameters<typeof seatNames>[0]) =>
  seatNames(seats, WORDS);

describe("seatNames", () => {
  it("names a human by their display name", () => {
    expect(names(human(1, "Sam"))[0]).toEqual({ name: "Sam", ai: false });
  });

  it("names an AI player by its seat number, and marks it", () => {
    expect(names(human(1, "Sam"), ai(), human(3, "Kim"), ai())).toEqual([
      { name: "Sam", ai: false },
      { name: "Bruno", ai: true },
      { name: "Kim", ai: false },
      { name: "Dario", ai: true },
    ]);
  });

  it("names an AI playing for a human who left after them", () => {
    expect(names(human(1, "Kim"), ai("Sam"))[1]).toEqual({
      name: "AI for Sam",
      ai: true,
    });
  });

  it("numbers a name already at the table, in seat order", () => {
    expect(
      names(
        human(1, "Sam"),
        human(2, "Kim"),
        human(3, "Sam"),
        human(4, "Sam"),
      ).map((each) => each?.name),
    ).toEqual(["Sam", "Kim", "Sam (2)", "Sam (3)"]);
  });

  it("numbers an AI's name rather than a human's that matches it", () => {
    expect(
      names(ai(), human(2, "Ada"), ai(), ai()).map((each) => each?.name),
    ).toEqual(["Ada (2)", "Ada", "Clara", "Dario"]);
  });

  it("numbers two AI players for humans of the same name", () => {
    expect(
      names(human(1, "Kim"), ai("Sam"), ai(), ai("Sam")).map(
        (each) => each?.name,
      ),
    ).toEqual(["Kim", "AI for Sam", "Clara", "AI for Sam (2)"]);
  });

  it("never numbers a name into one already at the table", () => {
    expect(
      names(human(1, "Sam (2)"), human(2, "Sam"), human(3, "Sam")).map(
        (each) => each?.name,
      ),
    ).toEqual(["Sam (2)", "Sam", "Sam (3)"]);
    expect(
      names(human(1, "Sam"), human(2, "Sam"), human(3, "Sam (2)")).map(
        (each) => each?.name,
      ),
    ).toEqual(["Sam", "Sam (3)", "Sam (2)"]);
  });

  it("gives a free seat no name", () => {
    expect(names(human(1, "Sam"), undefined)[1]).toBeNull();
  });
});
