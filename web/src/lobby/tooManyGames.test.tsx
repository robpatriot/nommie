// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  JoinOption,
  OccupantSchema,
  type GameSnapshot,
  type Occupant,
} from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { FAKE_CLOCK_START_MS, settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { ai, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

// A limit unlike the real one, so that the number shown is the refusal's.
const LIMIT = "7";
const NAME = "Table";
const KIM = human(2, "Kim");
const MESSAGE = t("errors.TOO_MANY_GAMES", { limit: LIMIT });

const refuse = (): never => {
  throw serverError(ErrorCode.TOO_MANY_GAMES, { limit: LIMIT });
};

async function lobbyWith(
  seats: readonly (Occupant | null)[] | null,
  join = JoinOption.FREE_SEAT,
) {
  const lobby: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      createGame: refuse,
      joinGame: refuse,
      takeAISeat: refuse,
    },
    lobby: { watchLobby: lobby.handler, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server });
  await screen.findByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
    expect(lobby.open()).toBe(1);
  });
  const entry = seats && {
    gameId: 7n,
    name: NAME,
    started: false,
    hostUserId: 2n,
    seats: Array.from(
      { length: 4 },
      (_, index) => seats[index] ?? create(OccupantSchema, {}),
    ),
    join,
    createdAt: timestampFromMs(FAKE_CLOCK_START_MS),
  };
  await act(async () => {
    users.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "w" } },
    });
    lobby.send({
      message: {
        case: "lists",
        value: { token: "t", gamesToJoin: entry ? [entry] : [] },
      },
    });
    await settle();
  });
  const settled = async () => {
    await act(async () => {
      await settle();
    });
  };
  return {
    ...app,
    settled,
    calls: (method: string) =>
      server.received.filter((call) => call.procedure.endsWith(`/${method}`)),
    async snapshot(game: GameSnapshot) {
      game.version = 5n;
      game.name = NAME;
      await vi.waitFor(() => {
        expect(games.open()).toBeGreaterThan(0);
      });
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
      await settled();
    },
  };
}

describe("a refusal for being in too many games", () => {
  it("has a message that names the limit given", () => {
    expect(MESSAGE).toContain(LIMIT);
  });

  it("is shown inside the create dialog, with no toast, when creating", async () => {
    const page = await lobbyWith(null);
    fireEvent.click(screen.getByRole("button", { name: t("lobby.create") }));
    const dialog = screen.getByRole("dialog", {
      name: t("lobby.createDialog.title"),
    });
    fireEvent.click(
      within(dialog).getByRole("button", {
        name: t("lobby.createDialog.create"),
      }),
    );
    await page.settled();

    const alerts = screen.getAllByRole("alert");
    expect(alerts).toHaveLength(1);
    expect(dialog.contains(alerts[0] ?? null)).toBe(true);
    expect(alerts[0]?.textContent).toContain(MESSAGE);
    expect(page.history.location.pathname).toBe("/");
    expect(page.calls("CreateGame")).toHaveLength(1);
  });

  it.each([
    {
      what: "a free seat",
      method: "JoinGame",
      seats: [KIM],
      join: JoinOption.FREE_SEAT,
    },
    {
      what: "an AI player's seat",
      method: "TakeAISeat",
      seats: [KIM, ai(), ai(), ai()],
      join: JoinOption.AI_SEAT,
    },
  ])(
    "is raised as a toast when joining $what",
    async ({ method, seats, join }) => {
      const page = await lobbyWith(seats, join);
      const card = () => screen.getByRole("article", { name: NAME });
      const button = () =>
        within(card()).getByRole<HTMLButtonElement>("button", {
          name: t("lobby.actions.join"),
        });
      fireEvent.click(button());
      await page.settled();
      await page.snapshot(pregameGame({ seats, join }));

      expect(screen.getByRole("alert").textContent).toContain(MESSAGE);
      expect(screen.queryByRole("dialog")).toBeNull();
      expect(page.history.location.pathname).toBe("/");
      expect(page.calls(method)).toHaveLength(1);
      expect(button().disabled).toBe(false);
    },
  );
});
