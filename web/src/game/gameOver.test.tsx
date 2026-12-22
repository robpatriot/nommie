// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  GameSnapshotSchema,
  OccupantSchema,
  Seat,
  Trump,
  type GameSnapshot,
  type Occupant,
} from "../gen/nommie/v1/game_pb";
import type { DeleteGameRequest } from "../gen/nommie/v1/game_service_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import {
  abandonedGame,
  ai,
  finishedGame,
  human,
  roundResult,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

function setup(
  options: { user?: User; deleteGame?: () => Promise<object> } = {},
) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: options.user ?? aUser() }),
      watchUser: users.handler,
    },
    game: {
      watchGame: games.handler,
      deleteGame: options.deleteGame ?? (() => Promise.resolve({})),
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
  return {
    ...app,
    server,
    games,
    /** Sends a game on the open stream, as the next version. */
    async show(game: GameSnapshot) {
      await opened();
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
      await screen.findByRole("main");
    },
    requests: (procedure: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${procedure}`))
        .map((call) => call.message),
    async settled() {
      await act(async () => {
        await settle();
      });
    },
  };
}

const click = (element: Element) => {
  fireEvent.click(element);
};
function pageButton(name: string): HTMLButtonElement {
  const found = screen
    .getAllByRole<HTMLButtonElement>("button", { name })
    .find((each) => !each.closest("dialog"));
  if (!found) throw new Error(`no button ${name} on the page`);
  return found;
}
const maybePageButton = (name: string) =>
  screen
    .queryAllByRole<HTMLButtonElement>("button", { name })
    .find((each) => !each.closest("dialog")) ?? null;
const dialog = () => screen.getByRole("dialog");
const dialogButton = (name: string) =>
  within(dialog()).getByRole<HTMLButtonElement>("button", { name });

const LEAVE = t("room.leave.button");
const DELETE = t("room.delete.button");
const SEAT_BACK = t("room.seatBack.button");

const BRUNO = () => ai(undefined, { displayName: "Bruno" });
const DARIO = () => ai(undefined, { displayName: "Dario" });
const TABLE = (): Occupant[] => [
  human(1, "Sam"),
  BRUNO(),
  human(3, "Kim"),
  DARIO(),
];

// A game of three rounds between Sam (seat 1), Bruno (AI, 2), Kim (3) and
// Dario (AI, 4). Worked out by hand from the rounds below:
//
//        bids made   rounds won   tricks   biggest round
//  Sam   1 of 3      1            3        12
//  Bruno 1 of 3      1            1        11
//  Kim   3 of 3      2            5        15
//  Dario 2 of 3      0            3        11
//
// Spades was the trump twice, hearts once; Sam chose the trump twice, Kim
// once. The totals are not the sums of the rounds, so that a page which
// added the rounds up would show.
const ROUNDS = [
  roundResult({
    handSize: 3,
    dealer: Seat.SEAT_4,
    trump: Trump.SPADES,
    trumpChooser: Seat.SEAT_1,
    bids: [2, 0, 1, 1],
    tricks: [2, 0, 1, 1],
    scores: [12, 0, 11, 11],
    made: [true, false, true, true],
  }),
  roundResult({
    handSize: 2,
    dealer: Seat.SEAT_1,
    trump: Trump.HEARTS,
    trumpChooser: Seat.SEAT_3,
    bids: [1, 1, 1, 0],
    tricks: [0, 1, 1, 0],
    scores: [0, 11, 11, 3],
    made: [false, true, true, false],
  }),
  roundResult({
    handSize: 4,
    dealer: Seat.SEAT_2,
    trump: Trump.SPADES,
    trumpChooser: Seat.SEAT_1,
    bids: [1, 1, 3, 0],
    tricks: [1, 0, 3, 2],
    scores: [4, 0, 15, 4],
    made: [false, false, true, true],
  }),
];
const TOTALS = [116, 114, 136, 118];

type Finished = NonNullable<Parameters<typeof finishedGame>[0]>;

function finished(options: Finished = {}): GameSnapshot {
  return finishedGame({
    seats: TABLE(),
    viewer: Seat.SEAT_1,
    completed: ROUNDS,
    totals: TOTALS,
    winners: [Seat.SEAT_3],
    ...options,
  });
}

const playerList = () =>
  screen.getByRole("list", { name: t("gameOver.stats.playerStats") });

function cardOf(name: string): HTMLElement {
  const found = within(playerList())
    .getAllByRole("listitem")
    .find((item) => within(item).queryByText(name) !== null);
  if (!found) throw new Error(`no player card for ${name}`);
  return found;
}

/** The scores panel's row for a player, found by the name in it. */
function scoreRow(name: string): HTMLElement {
  const found = within(screen.getByRole("table", { name: t("table.scores") }))
    .getAllByRole("row")
    .find((row) => within(row).queryByText(name) !== null);
  if (!found) throw new Error(`no scores row for ${name}`);
  return found;
}

/** The text of the value of a card's figure, found by its label. */
function figure(card: HTMLElement, label: string): string {
  const term = within(card)
    .getAllByText(label)
    .find((each) => each.tagName === "DT");
  if (!term) throw new Error(`no figure ${label}`);
  const value = term.nextElementSibling;
  if (value?.tagName !== "DD") throw new Error(`no value for ${label}`);
  return value.textContent.trim();
}

const FIGURES = {
  accuracy: t("gameOver.stats.bidAccuracy"),
  won: t("gameOver.stats.roundsWon"),
  tricks: t("gameOver.stats.totalTricks"),
  biggest: t("gameOver.stats.biggestRound"),
};

const tile = (label: string) => screen.getByRole("group", { name: label });
const maybeTile = (label: string) =>
  screen.queryByRole("group", { name: label });

function occurrences(text: string, part: string): number {
  return text.split(part).length - 1;
}

function playerNames(): string[] {
  return within(playerList())
    .getAllByRole("listitem")
    .map((item) => {
      const name = ["Sam", "Bruno", "Kim", "Dario"].find(
        (each) => within(item).queryByText(each) !== null,
      );
      return name ?? "?";
    });
}

describe("the finished game's page", () => {
  it("shows the kicker over the game's name as the one h1, and the number of rounds played", async () => {
    const room = setup();
    await room.show(finished());

    const heading = screen.getByRole("heading", { level: 1 });
    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
    expect(heading.textContent).toBe("Sam’s game");
    const kicker = screen.getByText(t("gameOver.kicker"));
    expect(
      kicker.compareDocumentPosition(heading) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      screen.getByText("All 3 rounds played. Here’s how the table did."),
    ).toBeTruthy();
    expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();
  });

  it("says the round, in the singular, for a game of one round", async () => {
    const room = setup();
    await room.show(finished({ completed: ROUNDS.slice(0, 1) }));

    expect(
      screen.getByText("The 1 round is played. Here’s how the table did."),
    ).toBeTruthy();
  });

  describe("the winners", () => {
    it("shows a chip labelled Winner holding the one winner's name", async () => {
      const room = setup();
      await room.show(finished({ winners: [Seat.SEAT_3] }));

      const chip = tile(t("gameOver.winner"));
      expect(chip.textContent).toContain("Kim");
      expect(maybeTile(t("gameOver.winners"))).toBeNull();
    });

    it("shows a chip labelled Winners holding each name in display order", async () => {
      const room = setup();
      await room.show(
        finished({
          viewer: Seat.SEAT_3,
          winners: [Seat.SEAT_2, Seat.SEAT_1, Seat.SEAT_4],
        }),
      );

      const chip = tile(t("gameOver.winners"));
      expect(maybeTile(t("gameOver.winner"))).toBeNull();
      const text = chip.textContent;
      // Seen from seat 3 the order is Kim, Dario, Sam, Bruno.
      const at = ["Dario", "Sam", "Bruno"].map((name) => text.indexOf(name));
      expect(at.every((index) => index >= 0)).toBe(true);
      expect(at).toEqual([...at].sort((a, b) => a - b));
      expect(text).not.toContain("Kim");
    });

    it("shows the seats in winners, though the totals say otherwise", async () => {
      const room = setup();
      await room.show(
        finished({ totals: [500, 1, 2, 3], winners: [Seat.SEAT_2] }),
      );

      const chip = tile(t("gameOver.winner"));
      expect(chip.textContent).toContain("Bruno");
      expect(chip.textContent).not.toContain("Sam");
      expect(cardOf("Bruno").textContent).toContain(t("gameOver.stats.winner"));
      expect(cardOf("Sam").textContent).not.toContain(
        t("gameOver.stats.winner"),
      );
    });

    it.each([
      [
        "all four seats win",
        [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4],
      ],
      ["no winner is listed", []],
    ])("marks nobody when %s", async (_n, winners) => {
      const room = setup();
      await room.show(finished({ winners }));

      expect(maybeTile(t("gameOver.winner"))).toBeNull();
      expect(maybeTile(t("gameOver.winners"))).toBeNull();
      for (const name of ["Sam", "Bruno", "Kim", "Dario"]) {
        expect(cardOf(name).textContent).not.toContain(
          t("gameOver.stats.winner"),
        );
      }
    });

    it("marks the winner's card with Winner, and no other", async () => {
      const room = setup();
      await room.show(finished({ winners: [Seat.SEAT_3, Seat.SEAT_4] }));

      for (const name of ["Kim", "Dario"]) {
        expect(cardOf(name).textContent).toContain(t("gameOver.stats.winner"));
      }
      for (const name of ["Sam", "Bruno"]) {
        expect(cardOf(name).textContent).not.toContain(
          t("gameOver.stats.winner"),
        );
      }
    });
  });

  describe("the names", () => {
    it("marks the viewer with you and an AI player with AI", async () => {
      const room = setup();
      await room.show(finished({ winners: [Seat.SEAT_1] }));

      expect(cardOf("Sam").textContent).toContain(t("table.you"));
      expect(cardOf("Sam").textContent).not.toContain(t("table.ai"));
      expect(cardOf("Bruno").textContent).toContain(t("table.ai"));
      expect(cardOf("Bruno").textContent).not.toContain(t("table.you"));
      expect(cardOf("Kim").textContent).not.toContain(t("table.you"));
      expect(cardOf("Kim").textContent).not.toContain(t("table.ai"));
      const chip = tile(t("gameOver.winner"));
      expect(chip.textContent).toContain(t("table.you"));
    });

    it("names an AI that played for a player who left by its own name, and marks it", async () => {
      const room = setup();
      await room.show(
        finished({
          seats: [
            human(1, "Sam"),
            BRUNO(),
            human(3, "Kim"),
            ai("Sam", { displayName: "Dario" }),
          ],
        }),
      );

      expect(cardOf("Dario").textContent).toContain(t("table.ai"));
      expect(playerList().textContent).not.toContain("AI for");
    });

    it("says under a stand-in's name which player it is and for whom, and under another AI only which player it is", async () => {
      const room = setup();
      await room.show(
        finished({
          seats: [
            human(1, "Sam"),
            ai(undefined, { displayName: "Bruno", major: 2, minor: 0 }),
            human(3, "Kim"),
            ai("Kim", { displayName: "Dario", major: 2, minor: 0 }),
          ],
        }),
      );

      expect(scoreRow("Dario").textContent).toContain(
        "Reckoner 2.0 · standing in for Kim",
      );
      expect(scoreRow("Bruno").textContent).toContain("Reckoner 2.0");
      expect(scoreRow("Bruno").textContent).not.toContain("standing in");
      expect(scoreRow("Sam").textContent).not.toContain("standing in");
    });

    it("says only whom a stand-in plays for when its personality cannot be named", async () => {
      const room = setup();
      await room.show(
        finished({
          seats: [
            human(1, "Sam"),
            BRUNO(),
            human(3, "Kim"),
            ai("Kim", { displayName: "Dario", personality: "unheard-of" }),
          ],
        }),
      );

      const text = scoreRow("Dario").textContent;
      expect(text).toContain("Standing in for Kim");
      expect(text).not.toContain("·");
    });

    it("gives a stand-in's name the tooltip, and an AI the host added none", async () => {
      const room = setup();
      await room.show(
        finished({
          seats: [
            human(1, "Sam"),
            BRUNO(),
            human(3, "Kim"),
            ai("Kim", { displayName: "Dario" }),
          ],
        }),
      );

      expect(
        within(cardOf("Dario")).getByText("Dario").getAttribute("title"),
      ).toBe("Standing in for Kim");
      expect(
        within(cardOf("Bruno")).getByText("Bruno").getAttribute("title"),
      ).toBeNull();
    });
  });

  describe("the player stats", () => {
    it("is a list under a level 2 heading of the same name, with four items in display order", async () => {
      const room = setup();
      await room.show(finished());

      expect(
        screen.getByRole("heading", {
          level: 2,
          name: t("gameOver.stats.playerStats"),
        }),
      ).toBeTruthy();
      expect(within(playerList()).getAllByRole("listitem")).toHaveLength(4);
      expect(playerNames()).toEqual(["Sam", "Bruno", "Kim", "Dario"]);
    });

    it("starts from the viewer's seat, else the seat the viewer left, else seat 1", async () => {
      const room = setup();
      await room.show(finished({ viewer: Seat.SEAT_3 }));
      expect(playerNames()).toEqual(["Kim", "Dario", "Sam", "Bruno"]);

      await room.show(finished({ viewer: undefined, awayFrom: Seat.SEAT_2 }));
      expect(playerNames()).toEqual(["Bruno", "Kim", "Dario", "Sam"]);

      await room.show(finished({ viewer: undefined }));
      expect(playerNames()).toEqual(["Sam", "Bruno", "Kim", "Dario"]);
    });

    it("shows each player's final score from the totals", async () => {
      const room = setup();
      await room.show(finished());

      expect(cardOf("Sam").textContent).toContain("116");
      expect(cardOf("Bruno").textContent).toContain("114");
      expect(cardOf("Kim").textContent).toContain("136");
      expect(cardOf("Dario").textContent).toContain("118");
    });

    it("shows each player's bid accuracy as a percentage and a count", async () => {
      const room = setup();
      await room.show(finished());

      const expected = [
        ["Sam", "33%", "1/3"],
        ["Bruno", "33%", "1/3"],
        ["Kim", "100%", "3/3"],
        ["Dario", "67%", "2/3"],
      ] as const;
      for (const [name, percent, fraction] of expected) {
        const value = figure(cardOf(name), FIGURES.accuracy);
        expect(value, name).toContain(percent);
        expect(value, name).toContain(fraction);
      }
      expect(t("gameOver.stats.percent", { value: 67 })).toBe("67%");
      expect(t("gameOver.stats.fraction", { made: 2, rounds: 3 })).toBe("2/3");
    });

    it("shows each player's rounds won, total tricks and biggest round", async () => {
      const room = setup();
      await room.show(finished());

      const expected = [
        ["Sam", "1", "3", "12"],
        ["Bruno", "1", "1", "11"],
        ["Kim", "2", "5", "15"],
        ["Dario", "0", "3", "11"],
      ] as const;
      for (const [name, won, tricks, biggest] of expected) {
        const card = cardOf(name);
        expect(figure(card, FIGURES.won), name).toBe(won);
        expect(figure(card, FIGURES.tricks), name).toBe(tricks);
        expect(figure(card, FIGURES.biggest), name).toBe(biggest);
      }
    });
  });

  describe("the highlight tiles", () => {
    it("names the most common trump and how often it was chosen", async () => {
      const room = setup();
      await room.show(finished());

      const text = tile(t("gameOver.stats.mostCommonTrump")).textContent;
      expect(text).toContain("Spades");
      expect(text).not.toContain("Hearts");
      expect(occurrences(text, t("gameOver.stats.times", { count: 2 }))).toBe(
        1,
      );
      expect(t("gameOver.stats.times", { count: 2 })).toBe("(2×)");
    });

    it("names every trump level at the top, with the count once", async () => {
      const room = setup();
      await room.show(
        finished({
          completed: [
            roundResult({ trump: Trump.HEARTS, trumpChooser: Seat.SEAT_1 }),
            roundResult({ trump: Trump.SPADES, trumpChooser: Seat.SEAT_2 }),
            roundResult({ trump: Trump.DIAMONDS, trumpChooser: Seat.SEAT_3 }),
          ],
        }),
      );

      const text = tile(t("gameOver.stats.mostCommonTrump")).textContent;
      for (const name of ["Spades", "Hearts", "Diamonds"]) {
        expect(text).toContain(name);
      }
      expect(text).not.toContain("Clubs");
      expect(text.indexOf("Spades")).toBeLessThan(text.indexOf("Hearts"));
      expect(text.indexOf("Hearts")).toBeLessThan(text.indexOf("Diamonds"));
      expect(occurrences(text, t("gameOver.stats.times", { count: 1 }))).toBe(
        1,
      );
    });

    it("names no trumps as such", async () => {
      const room = setup();
      await room.show(
        finished({
          completed: [
            roundResult({ trump: Trump.NONE, trumpChooser: Seat.SEAT_1 }),
          ],
        }),
      );

      expect(tile(t("gameOver.stats.mostCommonTrump")).textContent).toContain(
        "No trumps",
      );
    });

    it("names the player who chose the trump most often, as a name is shown, with the count", async () => {
      const room = setup();
      await room.show(finished());

      const text = tile(t("gameOver.stats.mostBidWins")).textContent;
      expect(text).toContain("Sam");
      expect(text).toContain(t("table.you"));
      expect(text).not.toContain("Kim");
      expect(occurrences(text, t("gameOver.stats.times", { count: 2 }))).toBe(
        1,
      );
    });

    it("names every top chooser in display order, with the count once", async () => {
      const room = setup();
      await room.show(
        finished({
          viewer: Seat.SEAT_3,
          completed: [
            roundResult({ trump: Trump.CLUBS, trumpChooser: Seat.SEAT_1 }),
            roundResult({ trump: Trump.CLUBS, trumpChooser: Seat.SEAT_3 }),
            roundResult({ trump: Trump.CLUBS, trumpChooser: Seat.SEAT_4 }),
          ],
        }),
      );

      const text = tile(t("gameOver.stats.mostBidWins")).textContent;
      // From seat 3 the order is Kim, Dario, Sam, Bruno.
      const at = ["Kim", "Dario", "Sam"].map((name) => text.indexOf(name));
      expect(at.every((index) => index >= 0)).toBe(true);
      expect(at).toEqual([...at].sort((a, b) => a - b));
      expect(text).not.toContain("Bruno");
      expect(occurrences(text, t("gameOver.stats.times", { count: 1 }))).toBe(
        1,
      );
    });

    it("shows neither tile with no completed rounds, but still the four cards with every figure 0", async () => {
      const room = setup();
      await room.show(
        finished({ completed: [], totals: [0, 0, 0, 0], winners: [] }),
      );

      expect(maybeTile(t("gameOver.stats.mostCommonTrump"))).toBeNull();
      expect(maybeTile(t("gameOver.stats.mostBidWins"))).toBeNull();
      expect(within(playerList()).getAllByRole("listitem")).toHaveLength(4);
      for (const name of ["Sam", "Bruno", "Kim", "Dario"]) {
        const card = cardOf(name);
        expect(figure(card, FIGURES.accuracy), name).toContain("0%");
        expect(figure(card, FIGURES.won), name).toBe("0");
        expect(figure(card, FIGURES.tricks), name).toBe("0");
        expect(figure(card, FIGURES.biggest), name).toBe("0");
      }
    });
  });

  describe("the scores and the history", () => {
    it("shows the scores table with each seat's total", async () => {
      const room = setup();
      await room.show(finished());

      const rows = within(
        screen.getByRole("table", { name: t("table.scores") }),
      ).getAllByRole("row");
      expect(rows.map((row) => row.querySelector("td")?.textContent)).toEqual([
        "116",
        "114",
        "136",
        "118",
      ]);
    });

    it("opens the round history, listing every completed round", async () => {
      const room = setup();
      await room.show(finished());

      click(pageButton(t("table.history.button")));
      const history = within(dialog());
      const rounds = history.getAllByRole("rowheader");
      expect(rounds).toHaveLength(3);
      for (const [index, row] of rounds.entries()) {
        expect(row.textContent).toContain(t("table.round", { n: index + 1 }));
      }
    });
  });

  it("shows the unknown-game line and the link home, and nothing else, for a finished state with no game", async () => {
    const room = setup();
    await room.show(
      create(GameSnapshotSchema, {
        gameId: 7n,
        state: { case: "finished", value: {} },
      }),
    );

    await screen.findByText(t("game.unknown"));
    expect(screen.getByRole("link", { name: t("game.lobby") })).toBeTruthy();
    expect(screen.queryByRole("heading", { level: 1 })).toBeNull();
    expect(screen.queryByRole("list")).toBeNull();
    expect(screen.queryByRole("table")).toBeNull();
    expect(maybePageButton(LEAVE)).toBeNull();
    expect(maybePageButton(DELETE)).toBeNull();
  });
});

const OCCUPIED: readonly Occupant[] = [
  human(1, "Sam"),
  BRUNO(),
  human(3, "Kim"),
  ai("Sam", { displayName: "Dario" }),
];

const tableList = () =>
  screen.queryByRole("list", { name: t("abandoned.table") });

function tableNames(): string[] {
  const list = tableList();
  if (!list) throw new Error("no abandoned table list");
  return within(list)
    .getAllByRole("listitem")
    .map((item) => {
      const text = item.textContent;
      return (
        ["Sam", "Bruno", "Kim", "Dario"].find((name) =>
          text.startsWith(name),
        ) ?? text
      );
    });
}

describe("the abandoned game's page", () => {
  it("shows the kicker over the game's name as the h1, and the description", async () => {
    const room = setup();
    await room.show(abandonedGame({ viewer: Seat.SEAT_1 }));

    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
    const heading = screen.getByRole("heading", { level: 1 });
    expect(heading.textContent).toBe("Sam’s game");
    const kicker = screen.getByText(t("abandoned.kicker"));
    expect(
      kicker.compareDocumentPosition(heading) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(screen.getByText(t("abandoned.description"))).toBeTruthy();
  });

  it("lists each occupied seat in display order under a level 2 heading of the same name", async () => {
    const room = setup();
    await room.show(abandonedGame({ seats: OCCUPIED, viewer: Seat.SEAT_3 }));

    expect(
      screen.getByRole("heading", { level: 2, name: t("abandoned.table") }),
    ).toBeTruthy();
    expect(tableNames()).toEqual(["Kim", "Dario", "Sam", "Bruno"]);
  });

  it("starts from the seat the viewer left, else seat 1", async () => {
    const room = setup();
    await room.show(abandonedGame({ seats: OCCUPIED, awayFrom: Seat.SEAT_4 }));
    expect(tableNames()).toEqual(["Dario", "Sam", "Bruno", "Kim"]);

    await room.show(abandonedGame({ seats: OCCUPIED }));
    expect(tableNames()).toEqual(["Sam", "Bruno", "Kim", "Dario"]);
  });

  it("marks the viewer with you and an AI player, a stand-in too, with AI", async () => {
    const room = setup();
    await room.show(abandonedGame({ seats: OCCUPIED, viewer: Seat.SEAT_3 }));

    const items = within(
      screen.getByRole("list", { name: t("abandoned.table") }),
    ).getAllByRole("listitem");
    const by = (name: string) => {
      const found = items.find((item) => item.textContent.startsWith(name));
      if (!found) throw new Error(`no item for ${name}`);
      return found.textContent;
    };
    expect(by("Kim")).toContain(t("table.you"));
    expect(by("Kim")).not.toContain(t("table.ai"));
    expect(by("Dario")).toContain(t("table.ai"));
    expect(by("Bruno")).toContain(t("table.ai"));
    expect(by("Sam")).not.toContain(t("table.ai"));
    expect(by("Sam")).not.toContain(t("table.you"));
  });

  it("puts the line Standing in for Sam under a stand-in's name, without its personality, and no line under other rows", async () => {
    const room = setup();
    await room.show(abandonedGame({ seats: OCCUPIED, viewer: Seat.SEAT_3 }));

    const items = within(
      screen.getByRole("list", { name: t("abandoned.table") }),
    ).getAllByRole("listitem");
    const by = (name: string) => {
      const found = items.find((item) => item.textContent.startsWith(name));
      if (!found) throw new Error(`no item for ${name}`);
      return found.textContent;
    };
    expect(by("Dario")).toContain("Standing in for Sam");
    expect(by("Dario")).not.toContain("Reckoner");
    for (const name of ["Sam", "Bruno", "Kim"]) {
      expect(by(name)).not.toContain("standing in");
      expect(by(name)).not.toContain("Standing in");
      expect(by(name)).not.toContain("Reckoner");
    }
  });

  it("gives a stand-in's name the tooltip, and an AI the host added none", async () => {
    const room = setup();
    await room.show(abandonedGame({ seats: OCCUPIED, viewer: Seat.SEAT_3 }));

    const list = screen.getByRole("list", { name: t("abandoned.table") });
    expect(within(list).getByText("Dario").getAttribute("title")).toBe(
      "Standing in for Sam",
    );
    expect(within(list).getByText("Bruno").getAttribute("title")).toBeNull();
  });

  it("leaves out the free seats", async () => {
    const free = create(OccupantSchema, {});
    const room = setup();
    await room.show(
      abandonedGame({
        seats: [
          human(1, "Sam"),
          free,
          free,
          ai("Sam", { displayName: "Dario" }),
        ],
      }),
    );

    expect(tableNames()).toEqual(["Sam", "Dario"]);
  });

  it.each([
    ["the snapshot sends no seats", []],
    [
      "every seat is free",
      Array.from({ length: 4 }, () => create(OccupantSchema, {})),
    ],
  ])("shows no list and no heading for it when %s", async (_n, seats) => {
    const room = setup();
    await room.show(abandonedGame({ seats }));

    await screen.findByText(t("abandoned.kicker"));
    expect(tableList()).toBeNull();
    expect(
      screen.queryByRole("heading", { name: t("abandoned.table") }),
    ).toBeNull();
  });

  it("replaces the Game Over page at once when a finished game turns abandoned", async () => {
    const room = setup();
    await room.show(
      finished({ completed: ROUNDS.slice(0, 1), winners: [Seat.SEAT_1] }),
    );
    await room.show(abandonedGame({ viewer: Seat.SEAT_1 }));

    await screen.findByText(t("abandoned.kicker"));
    expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();
  });
});

const PAGES = [
  ["finished", (o: { viewer?: Seat; hostUserId?: number } = {}) => finished(o)],
  [
    "abandoned",
    (o: { viewer?: Seat; hostUserId?: number } = {}) =>
      abandonedGame({ viewer: o.viewer }),
  ],
] as const;

describe.each(PAGES)("the buttons of the %s page", (_page, game) => {
  it.each([
    ["a seated viewer", Seat.SEAT_1],
    ["someone with no seat", undefined],
  ])(
    "let %s leave by going home, asking nothing and calling nothing",
    async (_who, viewer) => {
      const room = setup();
      await room.show(game({ viewer }));
      const before = room.server.received.length;

      click(pageButton(LEAVE));
      await room.settled();

      expect(screen.queryByRole("dialog")).toBeNull();
      expect(room.history.location.pathname).toBe("/");
      // The lobby the page goes to opens its own stream and asks for its
      // finished games; nothing else is sent.
      expect(
        room.server.received
          .slice(before)
          .filter(
            (call) =>
              !call.procedure.endsWith("/WatchLobby") &&
              !call.procedure.endsWith("/ListFinishedGames"),
          ),
      ).toEqual([]);
    },
  );

  it("show Delete game to an admin, the host or not", async () => {
    const room = setup({ user: aUser({ admin: true, id: 5n }) });
    await room.show(game({ viewer: Seat.SEAT_1, hostUserId: 1 }));

    expect(maybePageButton(DELETE)).not.toBeNull();
  });

  it("show no Delete game to anyone else, the host included", async () => {
    const room = setup({ user: aUser({ admin: false, id: 1n }) });
    await room.show(game({ viewer: Seat.SEAT_1, hostUserId: 1 }));

    expect(maybePageButton(LEAVE)).not.toBeNull();
    expect(maybePageButton(DELETE)).toBeNull();
  });

  it("have no Take your seat back, whatever the snapshot's viewer", async () => {
    const room = setup({ user: aUser({ admin: true }) });
    await room.show(game({ viewer: Seat.SEAT_1 }));
    expect(maybePageButton(SEAT_BACK)).toBeNull();

    await room.show(game({ viewer: undefined }));
    expect(maybePageButton(SEAT_BACK)).toBeNull();
  });

  it("ask before deleting, and call DeleteGame once with the game and the latest version, then go home with no notice", async () => {
    const room = setup({ user: aUser({ admin: true }) });
    await room.show(game({ viewer: Seat.SEAT_1 }));
    await room.show(game({ viewer: Seat.SEAT_1 }));

    click(pageButton(DELETE));
    expect(
      screen.getByRole("dialog", { name: t("room.delete.title") }),
    ).toBeTruthy();
    expect(room.requests("DeleteGame")).toHaveLength(0);
    click(dialogButton(t("room.delete.confirm")));
    await room.settled();

    const calls = room.requests("DeleteGame") as DeleteGameRequest[];
    expect(calls).toHaveLength(1);
    expect(calls[0]?.gameId).toBe(7n);
    expect(calls[0]?.version).toBe(2n);
    expect(room.history.location.pathname).toBe("/");
    expect(screen.queryByText(/was deleted/)).toBeNull();
    expect(
      screen.queryByText(t("notice.gameDeleted", { name: "Sam’s game" })),
    ).toBeNull();
  });

  it("close the delete dialog on cancelling, calling nothing, with the focus back on the button", async () => {
    const room = setup({ user: aUser({ admin: true }) });
    await room.show(game({ viewer: Seat.SEAT_1 }));

    click(pageButton(DELETE));
    click(dialogButton(t("room.delete.cancel")));
    await room.settled();

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.requests("DeleteGame")).toHaveLength(0);
    expect(room.history.location.pathname).toBe("/games/7");
    expect(document.activeElement).toBe(pageButton(DELETE));
  });

  it("disable Delete game and the dialog's confirm button, but not Leave, while an action is in hand", async () => {
    let finish: () => void = () => undefined;
    const pending = new Promise<object>((resolve) => {
      finish = () => {
        resolve({});
      };
    });
    const room = setup({
      user: aUser({ admin: true }),
      deleteGame: () => pending,
    });
    await room.show(game({ viewer: Seat.SEAT_1 }));

    click(pageButton(DELETE));
    click(dialogButton(t("room.delete.confirm")));
    await room.settled();

    expect(room.requests("DeleteGame")).toHaveLength(1);
    expect(pageButton(DELETE).disabled).toBe(true);
    expect(pageButton(LEAVE).disabled).toBe(false);
    const others = within(dialog())
      .getAllByRole<HTMLButtonElement>("button")
      .filter((each) => each.textContent !== t("room.delete.cancel"));
    expect(others.length).toBeGreaterThan(0);
    for (const button of others) expect(button.disabled).toBe(true);

    await act(async () => {
      finish();
      await settle();
    });
  });
});

describe("the finished game's page: Take your seat back", () => {
  it("is absent though the snapshot allows it", async () => {
    const room = setup();
    await room.show(
      finished({
        awayFrom: Seat.SEAT_1,
        viewer: undefined,
        canTakeSeatBack: true,
      }),
    );

    expect(maybePageButton(SEAT_BACK)).toBeNull();
  });
});

describe("the abandoned game's page: Take your seat back", () => {
  it("is absent for a viewer who left a seat", async () => {
    const room = setup();
    await room.show(abandonedGame({ awayFrom: Seat.SEAT_1 }));

    expect(maybePageButton(SEAT_BACK)).toBeNull();
  });
});
