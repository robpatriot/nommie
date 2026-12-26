import { describe, expect, it } from "vitest";
import { ai, human } from "../test/gameSnapshots";
import { seatNames, type NameWords } from "./seatNames";

const WORDS: NameWords = {
  repeated: (name, count) => `${name} (${String(count)})`,
};

const names = (...seats: Parameters<typeof seatNames>[0]) =>
  seatNames(seats, WORDS);

const robot = (displayName: string) => ai(undefined, { displayName });

describe("seatNames", () => {
  it("names a human by their display name", () => {
    expect(names(human(1, "Sam"))[0]).toEqual({ name: "Sam", ai: false });
  });

  it("names an AI player by the display name on its seat, and marks it", () => {
    expect(
      names(human(1, "Sam"), robot("Marvin"), human(3, "Kim"), robot("Orac")),
    ).toEqual([
      { name: "Sam", ai: false },
      { name: "Marvin", ai: true },
      { name: "Kim", ai: false },
      { name: "Orac", ai: true },
    ]);
  });

  it("names a stand-in by its own display name, and records whom it stands in for", () => {
    expect(
      names(human(1, "Kim"), ai("Sam", { displayName: "Marvin" }))[1],
    ).toEqual({ name: "Marvin", ai: true, standsInFor: "Sam" });
  });

  it("sets standsInFor for a stand-in alone", () => {
    const result = names(
      human(1, "Kim"),
      robot("Marvin"),
      ai("Sam", { displayName: "Orac" }),
    );
    expect(result[0]).not.toHaveProperty("standsInFor");
    expect(result[1]).not.toHaveProperty("standsInFor");
    expect(result[2]?.standsInFor).toBe("Sam");
  });

  it("numbers a name already at the table, in seat order", () => {
    expect(
      names(
        human(1, "Sam"),
        human(2, "Kim"),
        human(3, "Sam"),
        human(4, "Sam"),
      ).map((each) => each?.name),
    ).toEqual(["Sam (1)", "Kim", "Sam (2)", "Sam (3)"]);
  });

  it("numbers an AI's name rather than a human's that matches it", () => {
    expect(
      names(robot("Ada"), human(2, "Ada"), robot("Orac"), robot("Zen")).map(
        (each) => each?.name,
      ),
    ).toEqual(["Ada (2)", "Ada", "Orac", "Zen"]);
  });

  it("numbers AI players of the same name in seat order, after the humans", () => {
    expect(
      names(robot("HAL"), robot("Zen"), robot("HAL"), human(4, "HAL")).map(
        (each) => each?.name,
      ),
    ).toEqual(["HAL (2)", "Zen", "HAL (3)", "HAL"]);
  });

  it("numbers a stand-in's name like any other", () => {
    const result = names(human(1, "Kim"), ai("Sam", { displayName: "Kim" }));
    expect(result[1]).toEqual({
      name: "Kim (2)",
      ai: true,
      standsInFor: "Sam",
    });
  });

  it("never numbers a name into one already at the table", () => {
    expect(
      names(human(1, "Sam (2)"), human(2, "Sam"), human(3, "Sam")).map(
        (each) => each?.name,
      ),
    ).toEqual(["Sam (2)", "Sam (1)", "Sam (3)"]);
    expect(
      names(human(1, "Sam"), human(2, "Sam"), human(3, "Sam (2)")).map(
        (each) => each?.name,
      ),
    ).toEqual(["Sam (1)", "Sam (3)", "Sam (2)"]);
  });

  it("gives a free seat no name", () => {
    expect(names(human(1, "Sam"), undefined)[1]).toBeNull();
  });
});
