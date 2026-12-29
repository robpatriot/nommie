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
});

describe("matches", () => {
  const table = game({
    id: 4207n,
    name: "Friday Night",
    seats: [human(1, "Sam Carter"), ai(), human(3, "Kim"), ai("Lee Moss")],
  });

  it.each([
    ["part of the game's name, in another case", "DAY nig"],
    ["part of the id", "20"],
    ["part of a person's name", "carter"],
    ["the name of the person an AI player plays for", "lee moss"],
    ["a query with blanks round it", "  Friday  "],
    ["a blank query", "   "],
  ])("matches %s", (_what, query) => {
    expect(matches(table, query)).toBe(true);
  });

  it.each([
    ["a name that no one has", "Nobody"],
    ["the name drawn for an AI player's seat", "HAL"],
  ])("does not match %s", (_what, query) => {
    expect(matches(table, query)).toBe(false);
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

  it.each([
    [-5 * MIN, { unit: "justNow" }],
    [MIN - 1, { unit: "justNow" }],
    [MIN, { unit: "minutes", n: 1 }],
    [HOUR - 1, { unit: "minutes", n: 59 }],
    [HOUR, { unit: "hours", n: 1 }],
    [DAY - 1, { unit: "hours", n: 23 }],
    [DAY, { unit: "days", n: 1 }],
    [3 * DAY + 5 * HOUR, { unit: "days", n: 3 }],
  ])("of a game created %i ms ago is %o", (ms, age) => {
    expect(ago(ms)).toEqual(age);
  });
});
