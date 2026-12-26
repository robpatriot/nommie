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

describe("people who share a name", () => {
  it("are all numbered from 1 in seat order, and a lone name is not", () => {
    expect(
      names(human(1, "Sam"), human(2, "Kim"), undefined, human(4, "Sam")),
    ).toEqual(["Sam (1)", "Kim", undefined, "Sam (2)"]);
  });

  it("match without regard to case, each keeping its own spelling", () => {
    expect(names(human(1, "Sam"), human(2, "sam"), human(3, "SAM"))).toEqual([
      "Sam (1)",
      "sam (2)",
      "SAM (3)",
    ]);
  });

  it("match across NFC and NFD, each keeping its own spelling", () => {
    expect(names(human(1, "Jos\u00e9"), human(2, "JOSE\u0301"))).toEqual([
      "Jos\u00e9 (1)",
      "JOSE\u0301 (2)",
    ]);
  });

  it("do not match a name that differs by an accent", () => {
    expect(names(human(1, "Jose"), human(2, "Jos\u00e9"))).toEqual([
      "Jose",
      "Jos\u00e9",
    ]);
  });

  it("skip a number that would make a name someone has", () => {
    expect(
      names(human(1, "Sam (1)"), human(2, "Sam"), human(3, "Sam")),
    ).toEqual(["Sam (1)", "Sam (2)", "Sam (3)"]);
    expect(
      names(human(1, "sam (1)"), human(2, "Sam"), human(3, "Sam")),
    ).toEqual(["sam (1)", "Sam (2)", "Sam (3)"]);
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

  it("among AI players alone, leaves the first its name", () => {
    expect(names(robot("HAL"), robot("HAL"), robot("hal"))).toEqual([
      "HAL",
      "HAL (2)",
      "hal (3)",
    ]);
  });

  it("skips a number that would make a name someone has", () => {
    expect(names(robot("HAL"), robot("HAL"), human(3, "HAL (2)"))).toEqual([
      "HAL",
      "HAL (3)",
      "HAL (2)",
    ]);
  });
});

describe("the person a stand-in plays for", () => {
  it("keeps their name when nobody has it", () => {
    expect(standIns(human(1, "Kim"), standIn("Sam", "Orac"))).toEqual([
      undefined,
      "Sam",
    ]);
  });

  it("is numbered from 2 when a person at the table has the name", () => {
    const seats = [human(1, "Sam"), standIn("sam", "Orac")];
    expect(names(...seats)).toEqual(["Sam", "Orac"]);
    expect(standIns(...seats)).toEqual([undefined, "sam (2)"]);
  });

  it("is numbered when an AI seat has the name, and changes no seat's", () => {
    const seats = [standIn("Marvin", "Orac"), robot("Marvin")];
    expect(names(...seats)).toEqual(["Orac", "Marvin"]);
    expect(standIns(...seats)).toEqual(["Marvin (2)", undefined]);
  });

  it("is numbered last of all, after the AI players", () => {
    const seats = [human(1, "Kim"), standIn("Kim", "Orac"), robot("Kim")];
    expect(names(...seats)).toEqual(["Kim", "Orac", "Kim (2)"]);
    expect(standIns(...seats)).toEqual([undefined, "Kim (3)", undefined]);
  });

  it("is numbered when an earlier stand-in's person has the name", () => {
    expect(
      standIns(standIn("Sam", "Orac"), standIn("SAM", "Zen"), human(3, "Kim")),
    ).toEqual(["Sam", "SAM (2)", undefined]);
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
