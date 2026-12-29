// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  GameSnapshotSchema,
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
import { ai, finishedGame, human, roundResult } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

function setup(options: { user?: User } = {}) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: options.user ?? aUser() }),
      watchUser: users.handler,
    },
    game: {
      watchGame: games.handler,
      deleteGame: () => ({}),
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

describe("the finished game's page", () => {
  it("shows the name, the winner, each player's figures, the trumps and the scores", async () => {
    const room = setup();
    // Kim has the highest total: the winner is whoever the server says.
    await room.show(finished({ winners: [Seat.SEAT_2] }));

    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(
      "Sam’s game",
    );
    expect(tile(t("gameOver.winner")).textContent).toContain("Bruno");
    expect(cardOf("Sam").textContent).toContain(t("table.you"));
    expect(cardOf("Bruno").textContent).toContain(t("table.ai"));

    const expected = [
      ["Sam", "116", "33%", "1/3", "1", "3", "12"],
      ["Bruno", "114", "33%", "1/3", "1", "1", "11"],
      ["Kim", "136", "100%", "3/3", "2", "5", "15"],
      ["Dario", "118", "67%", "2/3", "0", "3", "11"],
    ] as const;
    for (const [name, score, percent, made, won, tricks, biggest] of expected) {
      const card = cardOf(name);
      expect(card.textContent, name).toContain(score);
      expect(figure(card, FIGURES.accuracy), name).toContain(percent);
      expect(figure(card, FIGURES.accuracy), name).toContain(made);
      expect(figure(card, FIGURES.won), name).toBe(won);
      expect(figure(card, FIGURES.tricks), name).toBe(tricks);
      expect(figure(card, FIGURES.biggest), name).toBe(biggest);
      expect(
        within(card).queryByText(t("gameOver.stats.winner")) !== null,
        name,
      ).toBe(name === "Bruno");
    }

    const twice = t("gameOver.stats.times", { count: 2 });
    const trump = tile(t("gameOver.stats.mostCommonTrump")).textContent;
    expect(trump).toContain("♠");
    expect(trump).not.toContain("♥");
    expect(trump).toContain(twice);
    const chooser = tile(t("gameOver.stats.mostBidWins")).textContent;
    expect(chooser).toContain("Sam");
    expect(chooser).not.toContain("Kim");
    expect(chooser).toContain(twice);

    expect(
      within(screen.getByRole("table", { name: t("table.scores") }))
        .getAllByRole("row")
        .map((row) => row.querySelector("td")?.textContent),
    ).toEqual(["116", "114", "136", "118"]);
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

  it("shows the unknown-game message and the link home for a finished state with no game", async () => {
    const room = setup();
    await room.show(
      create(GameSnapshotSchema, {
        gameId: 7n,
        state: { case: "finished", value: {} },
      }),
    );

    await screen.findByText(t("game.unknown.body"));
    expect(screen.getByRole("link", { name: t("game.lobby") })).toBeTruthy();
  });
});

describe("the buttons of the finished game's page", () => {
  it("leave by going home, asking nothing and calling nothing", async () => {
    const room = setup();
    await room.show(finished());
    click(pageButton(LEAVE));
    await room.settled();

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.history.location.pathname).toBe("/");
    expect(room.requests("LeaveGame")).toEqual([]);
  });

  it("show no Delete game to the host, who is no admin", async () => {
    const room = setup({ user: aUser({ admin: false, id: 1n }) });
    await room.show(finished({ viewer: Seat.SEAT_1, hostUserId: 1 }));

    expect(maybePageButton(LEAVE)).not.toBeNull();
    expect(maybePageButton(DELETE)).toBeNull();
  });

  it("ask before deleting, and call DeleteGame once with the game and the latest version, then go home with no notice", async () => {
    const room = setup({ user: aUser({ admin: true }) });
    await room.show(finished({ viewer: Seat.SEAT_1 }));
    await room.show(finished({ viewer: Seat.SEAT_1 }));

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
    expect(
      screen.queryByText(t("notice.gameDeleted", { name: "Sam’s game" })),
    ).toBeNull();
  });
});
