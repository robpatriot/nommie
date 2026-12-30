import { describe, expect, it } from "vitest";
import type { Occupant } from "../gen/nommie/v1/game_pb";
import { ai, human } from "../test/gameSnapshots";
import { seatNames, type NameWords } from "./seatNames";

const WORDS: NameWords = {
  repeated: (name, count) => `${name} (${String(count)})`,
};

const names = (...seats: (Occupant | undefined)[]) =>
  seatNames(seats, WORDS).map((each) => each?.name);

const standIns = (...seats: (Occupant | undefined)[]) =>
  seatNames(seats, WORDS).map((each) => each?.standsInFor);

const robot = (displayName: string) => ai(undefined, { displayName });
const standIn = (person: string, displayName: string) =>
  ai(person, { displayName });

/** Names match without regard to case or to NFC and NFD. */
const matching = (name: string) => name.normalize("NFC").toLowerCase();

it("marks an AI player, records whom a stand-in plays for, and gives a free seat no name", () => {
  expect(
    seatNames(
      [human(1, "Kim"), robot("Marvin"), standIn("Sam", "Orac"), undefined],
      WORDS,
    ),
  ).toEqual([
    { name: "Kim", ai: false },
    { name: "Marvin", ai: true },
    { name: "Orac", ai: true, standsInFor: "Sam" },
    null,
  ]);
});

describe("people who share a name", () => {
  it("are all numbered from 1 in seat order, and a lone name is not", () => {
    expect(
      names(human(1, "Sam"), human(2, "Kim"), undefined, human(4, "Sam")),
    ).toEqual(["Sam (1)", "Kim", undefined, "Sam (2)"]);
  });

  it("match across NFC and NFD, each keeping its own spelling", () => {
    expect(names(human(1, "Jos\u00e9"), human(2, "JOSE\u0301"))).toEqual([
      "Jos\u00e9 (1)",
      "JOSE\u0301 (2)",
    ]);
  });
});

describe("an AI player whose name is taken", () => {
  it("is numbered after all the people, wherever it sits", () => {
    expect(names(human(1, "Sam"), human(2, "Sam"), robot("Sam"))).toEqual([
      "Sam (1)",
      "Sam (2)",
      "Sam (3)",
    ]);
    expect(names(robot("Sam"), human(2, "Sam"), human(3, "Sam"))).toEqual([
      "Sam (3)",
      "Sam (1)",
      "Sam (2)",
    ]);
  });

  it("is numbered from 2 and leaves a lone person's name alone, in any case", () => {
    expect(names(robot("HAL"), human(2, "hal"))).toEqual(["HAL (2)", "hal"]);
  });
});

describe("the person a stand-in plays for", () => {
  it("is numbered last of all, after the AI players", () => {
    const seats = [human(1, "Kim"), standIn("Kim", "Orac"), robot("Kim")];
    expect(names(...seats)).toEqual(["Kim", "Orac", "Kim (2)"]);
    expect(standIns(...seats)).toEqual([undefined, "Kim (3)", undefined]);
  });
});

describe("every table of a few names", () => {
  const POOL: (Occupant | undefined)[] = [
    undefined,
    human(1, "Sam"),
    human(2, "sam"),
    human(3, "Sam (1)"),
    human(4, "Sam (2)"),
    robot("Sam"),
    robot("Zen"),
    standIn("SAM", "Sam"),
    standIn("Sam (3)", "Zen"),
  ];
  const tables = POOL.flatMap((a) =>
    POOL.flatMap((b) =>
      POOL.flatMap((c) => POOL.map((d) => [a, b, c, d] as const)),
    ),
  );

  it("shows names that are all distinct, and leaves no shared person's name bare", () => {
    for (const seats of tables) {
      const result = seatNames(seats, WORDS);
      const shown = result.flatMap((each) =>
        each
          ? [each.name, ...(each.standsInFor ? [each.standsInFor] : [])]
          : [],
      );
      const about = shown.join(" | ");
      expect(new Set(shown.map(matching)).size, about).toBe(shown.length);

      const people = seats.flatMap((seat) =>
        seat?.kind.case === "human"
          ? [matching(seat.kind.value.displayName)]
          : [],
      );
      seats.forEach((seat, index) => {
        if (seat?.kind.case !== "human") return;
        const own = seat.kind.value.displayName;
        const shared =
          people.filter((name) => name === matching(own)).length > 1;
        const got = result[index]?.name ?? "";
        if (shared) {
          expect(got.startsWith(`${own} (`), about).toBe(true);
        } else {
          expect(got, about).toBe(own);
        }
      });
    }
  });
});
