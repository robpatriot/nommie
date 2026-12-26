// @vitest-environment jsdom
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  JoinOption,
  OccupantSchema,
  Seat,
  type GameSnapshot,
  type Occupant,
} from "../gen/nommie/v1/game_pb";
import type {
  CreateGameRequest,
  EnterGameRequest,
  JoinGameRequest,
} from "../gen/nommie/v1/game_service_pb";
import type { LobbyGameSchema } from "../gen/nommie/v1/lobby_pb";
import {
  driveStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { ai, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** The signed-in person is Ada, user 1. */
const ME = human(1, "Ada");
const SAM = human(2, "Sam");

interface Entry {
  readonly id: bigint;
  readonly name: string;
  readonly locked?: boolean;
  readonly started?: boolean;
  readonly host?: number;
  readonly seats?: readonly Occupant[];
  readonly join?: JoinOption;
}

function entry(e: Entry): MessageInitShape<typeof LobbyGameSchema> {
  return {
    gameId: e.id,
    name: e.name,
    locked: e.locked ?? false,
    started: e.started ?? false,
    hostUserId: BigInt(e.host ?? 2),
    seats: Array.from(
      { length: 4 },
      (_, index) => e.seats?.[index] ?? create(OccupantSchema, {}),
    ),
    join: e.join ?? JoinOption.FREE_SEAT,
  };
}

interface Lists {
  readonly mine?: readonly Entry[];
  readonly join?: readonly Entry[];
  readonly watch?: readonly Entry[];
}

function setup() {
  const lobby: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      createGame: () => ({ gameId: 7n }),
      enterGame: () => ({}),
      joinGame: () => ({ version: 2n }),
      takeAISeat: () => ({ version: 2n }),
      deleteGame: () => ({}),
    },
    lobby: { watchLobby: lobby.handler, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server });
  const settled = () =>
    act(async () => {
      await settle();
      await settle();
    });
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });

  return {
    ...app,
    server,
    games,
    settled,
    async show(lists: Lists) {
      await vi.waitFor(() => {
        expect(lobby.open()).toBe(1);
      });
      await act(async () => {
        lobby.send({
          message: {
            case: "lists",
            value: {
              token: "t",
              myGames: (lists.mine ?? []).map(entry),
              gamesToJoin: (lists.join ?? []).map(entry),
              gamesToWatch: (lists.watch ?? []).map(entry),
            },
          },
        });
        await settle();
      });
    },
    /** Refuses the game's open stream, as the server does for a locked game. */
    async refuse() {
      await opened();
      await act(async () => {
        games.fail(serverError(ErrorCode.GAME_LOCKED));
        await settle();
      });
      await settled();
    },
    /** Sends a game on the stream opened last. */
    async serve(game: GameSnapshot) {
      await opened();
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
      await settled();
    },
    calls: <T,>(method: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${method}`))
        .map((call) => call.message as T),
  };
}

const article = (name: string) => screen.getByRole("article", { name });
const badge = (name: string) =>
  within(article(name)).queryByText(t("lobby.card.locked"));

async function press(element: HTMLElement) {
  await act(async () => {
    fireEvent.click(element);
    await settle();
  });
}

const cardButton = (card: string, name: string) =>
  within(article(card)).getByRole<HTMLButtonElement>("button", { name });

describe("a locked game's card", () => {
  it("shows the badge in every list, and no other card does", async () => {
    const s = setup();
    await s.show({
      mine: [
        { id: 1n, name: "Mine locked", locked: true, seats: [ME] },
        { id: 2n, name: "Mine open", seats: [ME] },
      ],
      join: [
        { id: 3n, name: "Join locked", locked: true, seats: [SAM] },
        { id: 4n, name: "Join open", seats: [SAM] },
      ],
      watch: [
        { id: 5n, name: "Watch locked", locked: true, started: true },
        { id: 6n, name: "Watch open", started: true },
      ],
    });

    for (const name of ["Mine locked", "Join locked", "Watch locked"]) {
      expect(badge(name), name).not.toBeNull();
    }
    for (const name of ["Mine open", "Join open", "Watch open"]) {
      expect(badge(name), name).toBeNull();
    }
  });

  it("comes and goes with the lists", async () => {
    const s = setup();
    await s.show({ join: [{ id: 3n, name: "Table" }] });
    expect(badge("Table")).toBeNull();
    await s.show({ join: [{ id: 3n, name: "Table", locked: true }] });
    expect(badge("Table")).not.toBeNull();
  });
});

describe("Join on a locked game", () => {
  async function pressJoin(join = JoinOption.FREE_SEAT) {
    const s = setup();
    await s.show({
      join: [{ id: 7n, name: "Table", locked: true, seats: [SAM], join }],
    });
    await press(cardButton("Table", t("lobby.actions.join")));
    return s;
  }

  it.each([
    ["a free seat", JoinOption.FREE_SEAT],
    ["an AI player's seat", JoinOption.AI_SEAT],
  ])(
    "opens the game's page for the code, and seats nobody, with %s",
    async (_name, join) => {
      const s = await pressJoin(join);
      await s.refuse();

      expect(s.history.location.pathname).toBe("/games/7");
      expect(
        screen.getByRole("heading", { name: t("game.locked.title") }),
      ).toBeTruthy();
      expect(s.calls("JoinGame")).toHaveLength(0);
      expect(s.calls("TakeAISeat")).toHaveLength(0);
      expect(s.calls("EnterGame")).toHaveLength(0);
      expect(
        screen.queryByText(t("notice.gameDeleted", { name: "Table" })),
      ).toBeNull();
    },
  );

  it("seats nobody once the code is given, until Take a seat is pressed", async () => {
    const s = await pressJoin();
    await s.refuse();

    fireEvent.change(
      screen.getByRole("textbox", { name: t("game.locked.code") }),
      { target: { value: "K7M4" } },
    );
    await press(screen.getByRole("button", { name: t("game.locked.enter") }));
    await s.settled();
    const entered = s.calls<EnterGameRequest>("EnterGame");
    expect(entered.map((r) => [r.gameId, r.code])).toEqual([[7n, "K7M4"]]);

    await s.serve(
      pregameGame({ seats: [SAM, null, null, null], hostUserId: 2 }),
    );
    expect(s.calls("JoinGame")).toHaveLength(0);
    expect(s.calls("TakeAISeat")).toHaveLength(0);

    await press(screen.getByRole("button", { name: t("setup.join.free") }));
    await s.settled();
    expect(s.calls("JoinGame")).toHaveLength(1);
  });

  it.each([
    {
      name: "a free seat",
      method: "JoinGame",
      game: () =>
        pregameGame({ seats: [SAM, null, null, null], hostUserId: 2 }),
    },
    {
      name: "an AI player's seat",
      method: "TakeAISeat",
      game: () =>
        pregameGame({ seats: [SAM, ai(), ai(), ai()], hostUserId: 2 }),
    },
  ])(
    "takes $name as today when the person may open the game",
    async ({ method, game }) => {
      const s = await pressJoin();
      const snapshot = game();
      await s.serve(snapshot);

      const calls = s.calls<JoinGameRequest>(method);
      expect(calls).toHaveLength(1);
      expect(calls[0]?.gameId).toBe(7n);
      expect(calls[0]?.version).toBe(snapshot.version);
      expect(s.history.location.pathname).toBe("/games/7");
      expect(s.calls("EnterGame")).toHaveLength(0);
    },
  );

  it("goes to the page of a person already seated, calling no seat", async () => {
    const s = await pressJoin();
    await s.serve(
      pregameGame({
        seats: [SAM, ME, null, null],
        hostUserId: 2,
        viewer: Seat.SEAT_2,
        joinCode: "K7M4",
      }),
    );

    expect(s.history.location.pathname).toBe("/games/7");
    expect(s.calls("JoinGame")).toHaveLength(0);
    expect(s.calls("TakeAISeat")).toHaveLength(0);
  });
});

describe("Delete on a game that turns out to be locked", () => {
  async function pressDelete() {
    const s = setup();
    await s.show({
      mine: [{ id: 7n, name: "Table", locked: true, host: 1, seats: [ME] }],
    });
    await press(cardButton("Table", t("lobby.actions.delete")));
    return s;
  }

  function expectNothingDone(s: ReturnType<typeof setup>) {
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(s.calls("DeleteGame")).toHaveLength(0);
    expect(s.calls("EnterGame")).toHaveLength(0);
    expect(s.history.location.pathname).toBe("/");
    expect(
      screen.queryByText(t("notice.gameDeleted", { name: "Table" })),
    ).toBeNull();
    expect(cardButton("Table", t("lobby.actions.delete")).disabled).toBe(false);
  }

  it("closes the dialog and calls nothing", async () => {
    const s = await pressDelete();
    expect(screen.getByRole("dialog")).toBeTruthy();
    await s.refuse();

    expectNothingDone(s);
  });

  it("calls nothing when confirmed before the game was refused", async () => {
    const s = await pressDelete();
    await press(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: t("room.delete.confirm"),
      }),
    );
    await s.refuse();

    expectNothingDone(s);
  });
});

describe("the Create game dialog", () => {
  async function openDialog() {
    const s = setup();
    await s.show({});
    await press(screen.getByRole("button", { name: t("lobby.create") }));
    return s;
  }
  const dialog = () => within(screen.getByRole("dialog"));
  const checkbox = () =>
    dialog().getByRole<HTMLInputElement>("checkbox", {
      name: t("lobby.createDialog.locked"),
    });
  const createButton = () =>
    dialog().getByRole("button", { name: t("lobby.createDialog.create") });

  it("has the checkbox, off at first, with a line about the code", async () => {
    await openDialog();

    expect(checkbox().checked).toBe(false);
    expect(
      dialog().getByText(t("lobby.createDialog.lockedHelper")),
    ).toBeTruthy();
  });

  it.each([
    { name: "left alone", presses: 0, locked: false },
    { name: "checked", presses: 1, locked: true },
    { name: "checked and unchecked", presses: 2, locked: false },
  ])(
    "sends locked as $locked with the box $name",
    async ({ presses, locked }) => {
      const s = await openDialog();
      for (let i = 0; i < presses; i++) fireEvent.click(checkbox());
      await press(createButton());
      await s.settled();

      const calls = s.calls<CreateGameRequest>("CreateGame");
      expect(calls).toHaveLength(1);
      expect(calls[0]?.locked).toBe(locked);
    },
  );
});
