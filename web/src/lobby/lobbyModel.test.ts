import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  JoinOption,
  OccupantSchema,
  type Occupant,
} from "../gen/nommie/v1/game_pb";
import {
  LobbyGameSchema,
  LobbyListsSchema,
  type LobbyGame,
} from "../gen/nommie/v1/lobby_pb";
import { ai, human } from "../test/gameSnapshots";
import {
  ageOf,
  cardControls,
  hostSeat,
  lobbyStats,
  matches,
  occupied,
} from "./lobbyModel";

const FREE = () => create(OccupantSchema, {});

/** A game of four seats; a seat not given is free. */
function game(
  fields: {
    id?: bigint;
    name?: string;
    started?: boolean;
    host?: bigint;
    seats?: readonly Occupant[];
    join?: JoinOption;
  } = {},
): LobbyGame {
  const seats = [...(fields.seats ?? [])];
  while (seats.length < 4) {
    seats.push(FREE());
  }
  return create(LobbyGameSchema, {
    gameId: fields.id ?? 1n,
    name: fields.name ?? "A game",
    started: fields.started ?? false,
    hostUserId: fields.host ?? 0n,
    seats,
    join: fields.join ?? JoinOption.FREE_SEAT,
  });
}

describe("lobbyStats", () => {
  it("takes the games to join from their total, those not sent included", () => {
    const lists = create(LobbyListsSchema, {
      gamesToJoin: [game({ id: 1n }), game({ id: 2n }), game({ id: 3n })],
      myGames: [game({ id: 4n })],
      gamesToWatch: [game({ id: 5n })],
      gamesToJoinTotal: 341,
    });
    expect(lobbyStats(lists).joinable).toBe(341);
  });

  it("takes the free seats from their total, not from the seats of the games sent", () => {
    const lists = create(LobbyListsSchema, {
      gamesToJoin: [game({ seats: [human(1, "Sam")] }), game({})],
      myGames: [game({ seats: [human(1, "Sam")] })],
      gamesToWatch: [game({ seats: [human(2, "Kim")] })],
      freeSeatsTotal: 612,
    });
    expect(lobbyStats(lists).seats).toBe(612);
  });

  it("adds the total of the games to watch to the started games of My games", () => {
    const lists = create(LobbyListsSchema, {
      myGames: [
        game({ id: 1n, started: true }),
        game({ id: 2n, started: false }),
        game({ id: 3n, started: true }),
      ],
      gamesToWatch: [game({ id: 4n, started: true })],
      gamesToWatchTotal: 250,
      // A game to join that is started is not counted.
      gamesToJoin: [game({ id: 6n, started: true })],
      gamesToJoinTotal: 1,
    });
    expect(lobbyStats(lists).inProgress).toBe(2 + 250);
  });

  it("is zero for empty lists", () => {
    expect(lobbyStats(create(LobbyListsSchema, {}))).toEqual({
      joinable: 0,
      seats: 0,
      inProgress: 0,
    });
  });
});

describe("occupied", () => {
  it("counts the seats that hold a person or an AI player", () => {
    expect(occupied(game({}))).toBe(0);
    expect(occupied(game({ seats: [human(1, "Sam")] }))).toBe(1);
    expect(occupied(game({ seats: [human(1, "Sam"), FREE(), ai()] }))).toBe(2);
    expect(
      occupied(
        game({ seats: [human(1, "Sam"), ai("Kim"), ai(), human(2, "L")] }),
      ),
    ).toBe(4);
  });
});

describe("matches", () => {
  const table = game({
    id: 4207n,
    name: "Friday Night",
    seats: [human(1, "Sam Carter"), ai(), human(3, "Kim"), ai("Lee Moss")],
  });

  it.each([
    ["the game's name", "Friday"],
    ["a part of the name", "day nig"],
    ["the id in decimal", "4207"],
    ["a part of the id", "20"],
    ["a person's display name", "Carter"],
    ["a part of a person's name", "im"],
    ["the person an AI player plays for", "Lee Moss"],
    ["a part of the name of that person", "moss"],
  ])("a query that is %s", (_what, query) => {
    expect(matches(table, query)).toBe(true);
  });

  it.each([["FRIDAY"], ["friday night"], ["sAm cArTeR"], ["LEE MOSS"]])(
    "without regard to case: %j",
    (query) => {
      expect(matches(table, query)).toBe(true);
    },
  );

  it("trims the query", () => {
    expect(matches(table, "  Friday  ")).toBe(true);
    expect(matches(table, "\t4207\n")).toBe(true);
  });

  it.each([[""], ["   "], ["\t\n"]])(
    "matches every game for the blank query %j",
    (query) => {
      expect(matches(table, query)).toBe(true);
      expect(matches(game({}), query)).toBe(true);
    },
  );

  it.each([["Saturday"], ["9999"], ["Nobody"]])(
    "does not match %j",
    (query) => {
      expect(matches(table, query)).toBe(false);
    },
  );

  it("does not match an id written in another form", () => {
    expect(matches(table, "0x106f")).toBe(false);
    expect(matches(table, "4,207")).toBe(false);
  });

  it("does not match the placeholder name of an AI player, which is no person", () => {
    const withAi = game({ name: "Table", seats: [human(1, "Sam"), ai()] });
    expect(matches(withAi, "Reckoner")).toBe(false);
  });
});

describe("hostSeat", () => {
  it("is the index of the seat whose person has the host's id", () => {
    const g = game({
      host: 3n,
      seats: [human(1, "Sam"), ai(), human(3, "Kim")],
    });
    expect(hostSeat(g)).toBe(2);
    expect(hostSeat(game({ host: 1n, seats: [human(1, "Sam")] }))).toBe(0);
  });

  it("is -1 when no seat holds the host", () => {
    expect(hostSeat(game({ host: 9n, seats: [human(1, "Sam")] }))).toBe(-1);
    expect(hostSeat(game({ host: 9n }))).toBe(-1);
  });
});

describe("cardControls", () => {
  const ME = 5n;
  const seated = [human(1, "Sam"), human(5, "Me")];
  const away = [human(1, "Sam"), ai("Me")];

  it("gives a seated person in My games the link to the game", () => {
    const c = cardControls("mine", game({ seats: seated, host: 1n }), ME);
    expect(c.enter).toBe("goTo");
    expect(c.watch).toBe(false);
    expect(c.delete).toBe(false);
    expect(c.aiSeat).toBe(false);
  });

  it("gives a person with no seat in My games Rejoin", () => {
    const c = cardControls("mine", game({ seats: away, host: 1n }), ME);
    expect(c.enter).toBe("rejoin");
    expect(c.delete).toBe(false);
  });

  it("adds Delete in My games when the person is the host, either way", () => {
    expect(
      cardControls("mine", game({ seats: seated, host: ME }), ME),
    ).toMatchObject({ enter: "goTo", delete: true });
    expect(
      cardControls("mine", game({ seats: away, host: ME }), ME),
    ).toMatchObject({ enter: "rejoin", delete: true });
  });

  it("gives Join and Watch to a game to join with a free seat", () => {
    const c = cardControls(
      "toJoin",
      game({ seats: [human(1, "Sam")], join: JoinOption.FREE_SEAT }),
      ME,
    );
    expect(c).toEqual({
      enter: "join",
      aiSeat: false,
      watch: true,
      delete: false,
    });
  });

  it("adds the note to Join when the seat is an AI player's", () => {
    const c = cardControls(
      "toJoin",
      game({
        seats: [human(1, "Sam"), ai(), ai(), ai()],
        join: JoinOption.AI_SEAT,
      }),
      ME,
    );
    expect(c).toEqual({
      enter: "join",
      aiSeat: true,
      watch: true,
      delete: false,
    });
  });

  it("gives Watch alone to a game to watch", () => {
    const c = cardControls(
      "toWatch",
      game({ seats: seated, host: ME, started: true }),
      ME,
    );
    expect(c).toEqual({
      enter: null,
      aiSeat: false,
      watch: true,
      delete: false,
    });
  });
});

describe("ageOf", () => {
  const NOW = Date.UTC(2026, 5, 1, 12);
  const MIN = 60_000;
  const HOUR = 60 * MIN;
  const DAY = 24 * HOUR;
  const ago = (ms: number) => ageOf(NOW - ms, NOW);

  it.each([[0], [1], [30_000], [MIN - 1], [-1], [-5 * MIN], [-3 * DAY]])(
    "is just now for %i ms ago, a future time included",
    (ms) => {
      expect(ago(ms)).toEqual({ unit: "justNow" });
    },
  );

  it.each([
    [MIN, 1],
    [MIN + 59_999, 1],
    [2 * MIN, 2],
    [59 * MIN, 59],
    [HOUR - 1, 59],
  ])("is whole minutes under an hour: %i ms is %i", (ms, n) => {
    expect(ago(ms)).toEqual({ unit: "minutes", n });
  });

  it.each([
    [HOUR, 1],
    [HOUR + 59 * MIN, 1],
    [2 * HOUR, 2],
    [23 * HOUR, 23],
    [DAY - 1, 23],
  ])("is whole hours under a day: %i ms is %i", (ms, n) => {
    expect(ago(ms)).toEqual({ unit: "hours", n });
  });

  it.each([
    [DAY, 1],
    [DAY + 23 * HOUR, 1],
    [2 * DAY, 2],
    [3 * DAY + 5 * HOUR, 3],
    [400 * DAY, 400],
  ])("is whole days from a day: %i ms is %i", (ms, n) => {
    expect(ago(ms)).toEqual({ unit: "days", n });
  });
});

describe("matches, given a finished game's name, id and seats", () => {
  const finished = {
    name: "Friday Night",
    gameId: 4207n,
    seats: [human(1, "Sam Carter"), ai(), human(3, "Kim"), ai("Lee Moss")],
  };

  it.each([
    ["the name", "Friday"],
    ["the id in decimal", "4207"],
    ["a part of the id", "20"],
    ["a person's display name", "carter"],
    ["the person an AI player plays for", "LEE MOSS"],
    ["a query with blanks round it", "  kim  "],
    ["a blank query", "   "],
  ])("matches a query that is %s", (_what, query) => {
    expect(matches(finished, query)).toBe(true);
  });

  it.each([["Saturday"], ["9999"], ["0x106f"]])(
    "does not match %j",
    (query) => {
      expect(matches(finished, query)).toBe(false);
    },
  );

  it("does not match the placeholder name of an AI player", () => {
    expect(
      matches(
        { name: "Table", gameId: 1n, seats: [human(1, "Sam"), ai()] },
        "Reckoner",
      ),
    ).toBe(false);
  });

  it("matches a game with no seats by name and id alone", () => {
    expect(matches({ name: "Empty", gameId: 12n, seats: [] }, "empty")).toBe(
      true,
    );
    expect(matches({ name: "Empty", gameId: 12n, seats: [] }, "kim")).toBe(
      false,
    );
  });
});
