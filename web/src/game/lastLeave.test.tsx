// @vitest-environment jsdom
// The last human playing a started game leaving it, which deletes it.
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { LeaveGameRequest } from "../gen/nommie/v1/game_service_pb";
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
  biddingGame,
  playingGame,
  trumpGame,
  type TableOptions,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/**
 * The room of game 7 on the fake server. LeaveGame answers that the game was
 * deleted, and it and TakeSeatBack answer only when `answer` is called.
 */
function setup() {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  let answer: () => void = () => undefined;
  const answered = new Promise<void>((resolve) => {
    answer = resolve;
  });
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      leaveGame: async () => {
        await answered;
        return { version: 0n, deleted: true };
      },
      takeSeatBack: async () => {
        await answered;
        return { version: 2n };
      },
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server, path: "/games/7" });
  const settled = () =>
    act(async () => {
      await settle();
    });
  return {
    ...app,
    games,
    settled,
    answer,
    async show(game: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      game.version = 1n;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
      await screen.findByRole("main");
    },
    sendDeleted() {
      games.send({ message: { case: "deleted", value: {} } });
    },
    requests: (procedure: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${procedure}`))
        .map((call) => call.message),
  };
}

type Room = ReturnType<typeof setup>;

const TABLES = [
  ["bidding", (o: TableOptions) => biddingGame(o)],
  ["trump choice", (o: TableOptions) => trumpGame(o)],
  ["play", (o: TableOptions) => playingGame(o)],
] as const;

function pageButton(name: string): HTMLButtonElement {
  const found = screen
    .getAllByRole<HTMLButtonElement>("button", { name })
    .find((each) => !each.closest("dialog"));
  if (!found) throw new Error(`no button ${name} on the page`);
  return found;
}

const deletedNotices = () =>
  screen.queryAllByText(t("notice.gameDeleted", { name: "Sam’s game" }));

/** How the stream's `deleted` message falls against the call's answer. */
const ORDERS = [
  [
    "the stream saying deleted before the answer",
    async (room: Room) => {
      await act(async () => {
        room.sendDeleted();
        await settle();
      });
      await act(async () => {
        room.answer();
        await settle();
      });
    },
  ],
  [
    "the stream saying deleted as the answer arrives",
    async (room: Room) => {
      await act(async () => {
        room.answer();
        room.sendDeleted();
        await settle();
      });
    },
  ],
  [
    // Leaving the page closes the game's stream, so a later message of it
    // cannot reach the page.
    "the answer first, which closes the game's stream",
    async (room: Room) => {
      await act(async () => {
        room.answer();
        await settle();
      });
      await vi.waitFor(() => {
        expect(room.games.open()).toBe(0);
      });
    },
  ],
] as const;

describe.each(TABLES)(
  "the last human playing leaves during %s",
  (_phase, table) => {
    it.each(ORDERS)(
      "is told the game will be deleted, and goes to the lobby with no notice, with %s",
      async (_order, finish) => {
        const room = setup();
        await room.show(
          table({
            viewer: Seat.SEAT_1,
            hostUserId: 1,
            leaveDeletesGame: true,
          }),
        );

        fireEvent.click(pageButton(t("room.leave.button")));
        const dialog = within(screen.getByRole("dialog"));
        expect(dialog.getByText(t("room.leave.startedLast"))).toBeTruthy();
        fireEvent.click(
          dialog.getByRole("button", { name: t("room.leave.confirm") }),
        );
        await room.settled();
        const calls = room.requests("LeaveGame") as LeaveGameRequest[];
        expect(calls).toHaveLength(1);
        expect(calls[0]).toMatchObject({ gameId: 7n, version: 1n });

        await finish(room);
        await room.settled();

        expect(room.history.location.pathname).toBe("/");
        expect(deletedNotices()).toHaveLength(0);
        expect(screen.queryByRole("alert")).toBeNull();
        expect(screen.queryByRole("dialog")).toBeNull();
      },
    );
  },
);

const OTHERS = [
  ["someone watching", {}],
  ["someone who left a seat", { awayFrom: Seat.SEAT_2 }],
  [
    "someone who left a seat and may take it back",
    { awayFrom: Seat.SEAT_2, canTakeSeatBack: true },
  ],
] as const;

describe.each(TABLES)(
  "a game deleted by its last human's leaving, during %s",
  (_phase, table) => {
    it.each(OTHERS)(
      "sends %s to the lobby with the notice once",
      async (_who, viewer) => {
        const room = setup();
        await room.show(table({ ...viewer, hostUserId: 2 }));

        await act(async () => {
          room.sendDeleted();
          await settle();
        });
        await room.settled();

        expect(room.history.location.pathname).toBe("/");
        expect(deletedNotices()).toHaveLength(1);
        expect(screen.queryByRole("alert")).toBeNull();
      },
    );
  },
);

describe("a game deleted while someone who left is taking the seat back", () => {
  it("sends them to the lobby with the notice once", async () => {
    const room = setup();
    await room.show(
      playingGame({
        awayFrom: Seat.SEAT_2,
        canTakeSeatBack: true,
        hostUserId: 2,
      }),
    );
    fireEvent.click(pageButton(t("room.seatBack.button")));
    await room.settled();
    expect(room.requests("TakeSeatBack")).toHaveLength(1);

    await act(async () => {
      room.sendDeleted();
      await settle();
    });
    await room.settled();

    expect(room.history.location.pathname).toBe("/");
    expect(deletedNotices()).toHaveLength(1);
  });
});
