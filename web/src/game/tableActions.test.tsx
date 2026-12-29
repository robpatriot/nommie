// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { LeaveGameRequest } from "../gen/nommie/v1/game_service_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, type ReceivedCall } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import {
  cards,
  finishedGame,
  playingGame,
  roundResult,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/**
 * The calls that are not the lobby's stream or its finished games, which
 * the page going home asks for by itself.
 */
function notLobby(calls: readonly ReceivedCall[]) {
  return calls.filter(
    (call) =>
      !call.procedure.endsWith("/WatchLobby") &&
      !call.procedure.endsWith("/ListFinishedGames"),
  );
}

/** The room of game 7 on the fake server; every action is accepted. */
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
      takeSeatBack: () => ({ version: 0n }),
      leaveGame: () => ({ version: 0n, deleted: false }),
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

const BUTTONS = {
  leave: t("room.leave.button"),
  seatBack: t("room.seatBack.button"),
  delete: t("room.delete.button"),
};

/** The room buttons on the page, by what they are. */
function shown() {
  return Object.entries(BUTTONS)
    .filter(([, name]) => maybePageButton(name) !== null)
    .map(([key]) => key);
}

describe("the table's actions", () => {
  it.each([
    [
      "Leave and Delete to the host",
      false,
      { viewer: Seat.SEAT_1, hostUserId: 1 },
      ["leave", "delete"],
    ],
    [
      "Leave alone to another player",
      false,
      { viewer: Seat.SEAT_1, hostUserId: 2 },
      ["leave"],
    ],
    [
      "Leave and Delete to an admin with no seat",
      true,
      { hostUserId: 2 },
      ["leave", "delete"],
    ],
    [
      "Take your seat back to someone who may",
      false,
      { awayFrom: Seat.SEAT_1, canTakeSeatBack: true, hostUserId: 2 },
      ["leave", "seatBack"],
    ],
  ] as const)("show %s", async (_what, admin, options, expected) => {
    const room = setup({ user: aUser({ admin }) });
    await room.show(playingGame(options));
    expect(shown()).toEqual(expected);
  });

  it("let a viewer with no seat leave by going home, calling nothing", async () => {
    const room = setup();
    await room.show(playingGame({ hostUserId: 2 }));
    const before = room.server.received.length;

    click(pageButton(BUTTONS.leave));
    await room.settled();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.history.location.pathname).toBe("/");
    expect(notLobby(room.server.received.slice(before))).toEqual([]);
  });

  it.each([
    [false, "started"],
    [true, "startedLast"],
  ] as const)(
    "say in the leave dialog what leaving does, deleting the game as %s",
    async (deletes, body) => {
      const room = setup();
      await room.show(
        playingGame({ viewer: Seat.SEAT_1, leaveDeletesGame: deletes }),
      );
      click(pageButton(BUTTONS.leave));
      expect(within(dialog()).getByText(t(`room.leave.${body}`))).toBeTruthy();
    },
  );
});

const T1: TrickSpec = {
  leader: Seat.SEAT_1,
  cards: cards("2S 3S 4S 5S"),
  winner: Seat.SEAT_4,
};
const T2: TrickSpec = {
  leader: Seat.SEAT_4,
  cards: cards("2D 3D 4D 5D"),
  winner: Seat.SEAT_3,
};
const T3: TrickSpec = {
  leader: Seat.SEAT_3,
  cards: cards("6S 7S 8S 9S"),
  winner: Seat.SEAT_1,
};

describe("the table's actions during a hold", () => {
  function playing(
    done: number,
    extra: NonNullable<Parameters<typeof playingGame>[0]> = {},
  ) {
    return playingGame({
      viewer: Seat.SEAT_1,
      round: 1,
      handSize: 5,
      hand: cards("2H 3H"),
      tricks: [T1, T2, T3].slice(0, done),
      hostUserId: 1,
      ...extra,
    });
  }

  it("carry the version of the latest snapshot, not of the moment held", async () => {
    const room = setup();
    await room.show(playing(1));
    await room.show(
      playing(2, {
        leader: Seat.SEAT_3,
        plays: cards("6C"),
        toAct: Seat.SEAT_4,
      }),
    );
    await room.show(
      playing(3, {
        leader: Seat.SEAT_1,
        plays: cards("6C 7C"),
        toAct: Seat.SEAT_3,
        leaveDeletesGame: true,
      }),
    );

    click(pageButton(BUTTONS.leave));
    // The dialog follows the latest snapshot, not the held one.
    expect(
      within(dialog()).getByText(t("room.leave.startedLast")),
    ).toBeTruthy();
    click(dialogButton(t("room.leave.confirm")));
    await room.settled();

    const calls = room.requests("LeaveGame") as LeaveGameRequest[];
    expect(calls).toHaveLength(1);
    expect(calls[0]?.version).toBe(3n);
  });

  it("are Leave alone, going home with no call, when the latest game is finished", async () => {
    const room = setup();
    const ending = playingGame({
      viewer: Seat.SEAT_1,
      round: 1,
      handSize: 3,
      hand: cards("2H"),
      tricks: [T1, T2],
      leader: Seat.SEAT_2,
      plays: cards("9C 10C JC"),
      toAct: Seat.SEAT_1,
      playable: cards("2H"),
      hostUserId: 1,
      canTakeSeatBack: true,
    });
    await room.show(ending);
    await room.show(
      finishedGame({
        viewer: Seat.SEAT_1,
        completed: [
          roundResult({
            dealer: Seat.SEAT_4,
            bids: [1, 1, 1, 0],
            tricks: [1, 1, 1, 0],
            scores: [11, 11, 11, 10],
            handSize: 3,
            trumpChooser: Seat.SEAT_1,
            made: [true, true, true, true],
          }),
        ],
        lastTrick: T3,
        hostUserId: 1,
        canTakeSeatBack: true,
      }),
    );
    // The hold shows the table over the finished game.
    await screen.findByRole("list", { name: t("table.seats") });

    expect(shown()).toEqual(["leave"]);
    const before = room.server.received.length;
    click(pageButton(BUTTONS.leave));
    await room.settled();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.history.location.pathname).toBe("/");
    expect(notLobby(room.server.received.slice(before))).toEqual([]);
  });
});
