// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  GameSnapshotSchema,
  Seat,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import type {
  DeleteGameRequest,
  LeaveGameRequest,
  TakeSeatBackRequest,
} from "../gen/nommie/v1/game_service_pb";
import { IntlProvider } from "use-intl";
import { MESSAGES } from "../i18n/messages";
import { PlayView } from "../table/PlayView";
import type { User } from "../gen/nommie/v1/user_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import {
  ai,
  biddingGame,
  cards,
  finishedGame,
  human,
  playingGame,
  roundResult,
  trumpGame,
  type TableOptions,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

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

const TABLES = [
  ["bidding", (o: TableOptions) => biddingGame(o)],
  ["trump choice", (o: TableOptions) => trumpGame(o)],
  ["play", (o: TableOptions) => playingGame(o)],
] as const;

describe("the table's actions", () => {
  describe.each(TABLES)("during %s", (_phase, table) => {
    it("end the side column with Leave and Delete for the host", async () => {
      const room = setup();
      await room.show(table({ viewer: Seat.SEAT_1, hostUserId: 1 }));

      expect(shown()).toEqual(["leave", "delete"]);
    });

    it("end it with Leave alone for a player who is not the host", async () => {
      const room = setup();
      await room.show(table({ viewer: Seat.SEAT_1, hostUserId: 2 }));

      expect(shown()).toEqual(["leave"]);
    });

    it("end it with Leave and Delete for an admin who is not the host, with no seat", async () => {
      const room = setup({ user: aUser({ admin: true }) });
      await room.show(table({ hostUserId: 2 }));

      expect(shown()).toEqual(["leave", "delete"]);
    });

    it("add Take your seat back when the snapshot allows it", async () => {
      const room = setup();
      await room.show(
        table({
          awayFrom: Seat.SEAT_1,
          canTakeSeatBack: true,
          hostUserId: 2,
        }),
      );

      expect(shown()).toEqual(["leave", "seatBack"]);
    });

    it("leave out Take your seat back when it is not allowed", async () => {
      const room = setup();
      await room.show(table({ viewer: Seat.SEAT_1, canTakeSeatBack: false }));

      expect(shown()).not.toContain("seatBack");
    });
  });

  it("come under the scores", async () => {
    const room = setup();
    await room.show(playingGame({ viewer: Seat.SEAT_1, hostUserId: 1 }));

    const scores = screen.getByRole("table", { name: t("table.scores") });
    for (const name of Object.values(BUTTONS)) {
      const found = maybePageButton(name);
      if (!found) continue;
      expect(
        scores.compareDocumentPosition(found) &
          Node.DOCUMENT_POSITION_FOLLOWING,
        name,
      ).toBeTruthy();
    }
    expect(shown()).toContain("leave");
  });

  it("show Delete to the host by user id, not by seat", async () => {
    const room = setup({ user: aUser({ id: 5n }) });
    await room.show(playingGame({ viewer: Seat.SEAT_1, hostUserId: 5 }));
    expect(shown()).toContain("delete");

    await room.show(playingGame({ viewer: Seat.SEAT_1, hostUserId: 1 }));
    expect(shown()).not.toContain("delete");
  });

  it("let a viewer with no seat leave by going home, calling nothing", async () => {
    const room = setup();
    await room.show(playingGame({ hostUserId: 2 }));
    const before = room.server.received.length;

    click(pageButton(BUTTONS.leave));
    await room.settled();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.history.location.pathname).toBe("/");
    expect(room.server.received.slice(before)).toEqual([]);
  });

  it("call TakeSeatBack from Take your seat back", async () => {
    const room = setup();
    await room.show(
      biddingGame({ awayFrom: Seat.SEAT_1, canTakeSeatBack: true }),
    );
    click(pageButton(BUTTONS.seatBack));
    await room.settled();

    const calls = room.requests("TakeSeatBack") as TakeSeatBackRequest[];
    expect(calls).toHaveLength(1);
    expect(calls[0]?.gameId).toBe(7n);
    expect(calls[0]?.version).toBe(1n);
  });

  describe("the leave dialog", () => {
    it.each([
      ["a game with other players", false, "started"],
      ["the last player", true, "startedLast"],
    ] as const)("tells %s what leaving does", async (_n, ends, body) => {
      const room = setup();
      await room.show(
        playingGame({ viewer: Seat.SEAT_1, leaveEndsGame: ends }),
      );
      click(pageButton(BUTTONS.leave));

      expect(
        screen.getByRole("dialog", { name: t("room.leave.title") }),
      ).toBeTruthy();
      expect(within(dialog()).getByText(t(`room.leave.${body}`))).toBeTruthy();
      expect(document.activeElement).toBe(dialogButton(t("room.leave.cancel")));
    });

    it("follows the latest snapshot while it is open", async () => {
      const room = setup();
      await room.show(playingGame({ viewer: Seat.SEAT_1 }));
      click(pageButton(BUTTONS.leave));
      expect(within(dialog()).getByText(t("room.leave.started"))).toBeTruthy();

      await room.show(
        playingGame({ viewer: Seat.SEAT_1, leaveEndsGame: true }),
      );
      expect(
        within(dialog()).getByText(t("room.leave.startedLast")),
      ).toBeTruthy();
    });

    it("calls LeaveGame on confirming, then goes home", async () => {
      const room = setup();
      await room.show(playingGame({ viewer: Seat.SEAT_1 }));
      click(pageButton(BUTTONS.leave));
      click(dialogButton(t("room.leave.confirm")));
      await room.settled();

      const calls = room.requests("LeaveGame") as LeaveGameRequest[];
      expect(calls).toHaveLength(1);
      expect(calls[0]?.gameId).toBe(7n);
      expect(room.history.location.pathname).toBe("/");
    });

    it("is closed by Stay, calling nothing, with the focus back on Leave", async () => {
      const room = setup();
      await room.show(playingGame({ viewer: Seat.SEAT_1 }));
      click(pageButton(BUTTONS.leave));
      click(dialogButton(t("room.leave.cancel")));
      await room.settled();

      expect(screen.queryByRole("dialog")).toBeNull();
      expect(room.requests("LeaveGame")).toHaveLength(0);
      expect(document.activeElement).toBe(pageButton(BUTTONS.leave));
    });
  });

  it("call DeleteGame from the delete dialog, then go home", async () => {
    const room = setup();
    await room.show(playingGame({ viewer: Seat.SEAT_1, hostUserId: 1 }));
    click(pageButton(BUTTONS.delete));
    expect(
      screen.getByRole("dialog", { name: t("room.delete.title") }),
    ).toBeTruthy();
    click(dialogButton(t("room.delete.confirm")));
    await room.settled();

    const calls = room.requests("DeleteGame") as DeleteGameRequest[];
    expect(calls).toHaveLength(1);
    expect(calls[0]?.gameId).toBe(7n);
    expect(room.history.location.pathname).toBe("/");
  });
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
        leaveEndsGame: true,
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
    expect(room.server.received.slice(before)).toEqual([]);
  });

  it("are not drawn over an abandoned game, which no hold can show the table over", async () => {
    const room = setup();
    await room.show(
      playingGame({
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
      }),
    );
    await room.show(
      create(GameSnapshotSchema, {
        gameId: 7n,
        name: "Sam’s game",
        viewer: { seat: Seat.SEAT_1 },
        state: {
          case: "abandoned",
          value: { seats: [human(1, "Sam"), ai(), ai(), ai()] },
        },
      }),
    );
    await screen.findByText(t("game.abandoned"));

    // An abandoned snapshot holds no trick, so no hold shows the table over
    // it, and none of the table's buttons is on the page.
    expect(shown()).toEqual([]);
    expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();
  });
});

describe("the table gallery's play view, drawn with no actions", () => {
  it("shows none of the room's buttons", async () => {
    render(
      <IntlProvider locale="en-GB" messages={MESSAGES["en-GB"]}>
        <PlayView
          snapshot={playingGame({
            viewer: Seat.SEAT_1,
            hostUserId: 1,
            canTakeSeatBack: true,
          })}
        />
      </IntlProvider>,
    );

    expect(
      await screen.findByRole("list", { name: t("table.seats") }),
    ).toBeTruthy();
    for (const name of Object.values(BUTTONS)) {
      expect(screen.queryAllByRole("button", { name }), name).toHaveLength(0);
    }
  });
});
