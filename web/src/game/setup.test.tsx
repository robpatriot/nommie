// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { JoinOption, Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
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
import { ai, biddingGame, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const accepted = () => ({ version: 0n });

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
      joinGame: accepted,
      takeAISeat: accepted,
      setReady: accepted,
      addAI: accepted,
      removeAI: accepted,
      removePlayer: accepted,
      startGame: accepted,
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
    },
  };
}

async function settled() {
  await act(async () => {
    await settle();
  });
}

const button = (name: string) =>
  screen.getByRole<HTMLButtonElement>("button", { name });
const maybeButton = (name: string) =>
  screen.queryByRole<HTMLButtonElement>("button", { name });
const press = (name: string) => {
  fireEvent.click(button(name));
};

function sectionOf(title: string): HTMLElement {
  const parent = screen.getByRole("heading", { name: title }).parentElement;
  if (!parent) throw new Error(`no section for ${title}`);
  return parent;
}

/** The seat list's row for a seat. */
function row(n: number): HTMLElement {
  const rows = within(sectionOf(t("setup.seats.title"))).getByRole("list");
  const found = rows.children[n - 1];
  if (!(found instanceof HTMLElement)) throw new Error(`no row ${String(n)}`);
  return found;
}

const aiPanel = () => within(sectionOf(t("setup.ai.title")));

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");
const LEE = human(3, "Lee");
const ROBIN = human(4, "Robin");

/** Sam, the signed-in user, sits first and is a guest of Kim's game. */
const GUEST = () =>
  pregameGame({
    seats: [SAM, KIM, null, null],
    hostUserId: 2,
    viewer: Seat.SEAT_1,
  });

describe("the setup screen", () => {
  it("changes with a later snapshot, and gives way to the table when the game starts", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, KIM, null, null],
        ready: [Seat.SEAT_1],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.kicker"));
    expect(within(row(2)).getByText(t("setup.seats.notReady"))).toBeTruthy();

    await room.show(
      pregameGame({
        seats: [SAM, KIM, LEE, null],
        ready: [Seat.SEAT_1, Seat.SEAT_2],
        viewer: Seat.SEAT_1,
      }),
    );
    expect(within(row(2)).getByText(t("setup.seats.ready"))).toBeTruthy();
    expect(row(3).textContent).toContain("Lee");

    await room.show(biddingGame({ viewer: Seat.SEAT_1 }));
    await screen.findByRole("list", { name: t("table.seats") });
    expect(screen.queryByText(t("setup.kicker"))).toBeNull();
  });
});

describe("the stat cards", () => {
  type Card = "total" | "ai" | "ready";
  const LABELS = {
    total: t("setup.stats.total.label"),
    ai: t("setup.stats.ai.label"),
    ready: t("setup.stats.ready.label"),
  };
  function card(which: Card) {
    const parent = screen.getByText(LABELS[which]).parentElement;
    if (!parent) throw new Error("no card");
    return within(parent);
  }

  it("count the seats taken, the AI players and the seats ready", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), KIM, null],
        ready: [Seat.SEAT_1],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.kicker"));
    expect(card("total").getByText("3/4")).toBeTruthy();
    expect(card("ai").getByText("1")).toBeTruthy();
    expect(card("ready").getByText("2/4")).toBeTruthy();
  });

  it("count readiness by not_ready_seats, and not by a seat's own flag", async () => {
    const game = pregameGame({
      seats: [SAM, KIM, null, null],
      ready: [Seat.SEAT_1],
      viewer: Seat.SEAT_1,
    });
    if (game.state.case !== "pregame") throw new Error("not a pregame");
    for (const seat of game.state.value.seats) seat.ready = !seat.ready;
    const room = setup();
    await room.show(game);
    await screen.findByText(t("setup.kicker"));

    expect(card("ready").getByText("1/4")).toBeTruthy();
    expect(within(row(1)).getByText(t("setup.seats.ready"))).toBeTruthy();
    expect(within(row(2)).getByText(t("setup.seats.notReady"))).toBeTruthy();
  });
});

describe("the status line", () => {
  const list = (names: string[]) =>
    new Intl.ListFormat("en-GB", { type: "conjunction" }).format(names);

  it.each([
    {
      name: "free seats before seats not ready",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, null, null],
          viewer: Seat.SEAT_1,
        }),
      text: () => t("setup.status.players", { n: 2 }),
    },
    {
      name: "the viewer alone, when theirs is the one seat not ready",
      game: () =>
        pregameGame({
          seats: [SAM, ai(), KIM, ai()],
          ready: [Seat.SEAT_3],
          viewer: Seat.SEAT_1,
        }),
      text: () => t("setup.status.notReady", { viewer: "only", names: "" }),
    },
    {
      name: "the viewer and others, others in seat order",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, LEE, ROBIN],
          viewer: Seat.SEAT_2,
          hostUserId: 1,
        }),
      text: () =>
        t("setup.status.notReady", {
          viewer: "also",
          names: list(["Sam", "Lee", "Robin"]),
        }),
    },
    {
      name: "that the host may start, for the host",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, ai(), ai()],
          ready: [Seat.SEAT_1, Seat.SEAT_2],
          viewer: Seat.SEAT_1,
        }),
      text: () => t("setup.status.start"),
    },
    {
      name: "the host to start, for another seated player",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, ai(), ai()],
          ready: [Seat.SEAT_1, Seat.SEAT_2],
          hostUserId: 2,
          viewer: Seat.SEAT_1,
        }),
      text: () => t("setup.status.host", { name: "Kim" }),
    },
  ])("says $name", async ({ game, text }) => {
    const room = setup();
    await room.show(game());
    await screen.findByText(t("setup.kicker"));
    expect(screen.getAllByText(text())).toHaveLength(1);
  });
});

describe("the seat list", () => {
  it("shows each seat's player, markers and readiness", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(undefined, { displayName: "Marvin" }), KIM, null],
        ready: [Seat.SEAT_3],
        hostUserId: 1,
        viewer: Seat.SEAT_3,
      }),
    );
    await screen.findByText(t("setup.kicker"));

    const marks = {
      host: t("setup.seats.host"),
      you: t("table.you"),
      ai: t("table.ai"),
      ready: t("setup.seats.ready"),
      notReady: t("setup.seats.notReady"),
      open: t("setup.seats.open"),
    };
    const shown = (n: number) =>
      Object.entries(marks)
        .filter(([, text]) => within(row(n)).queryByText(text) !== null)
        .map(([mark]) => mark);
    expect(row(1).textContent).toContain("Sam");
    expect(shown(1)).toEqual(["host", "notReady"]);
    expect(row(2).textContent).toContain("Marvin");
    expect(shown(2)).toEqual(["ai", "ready"]);
    expect(row(3).textContent).toContain("Kim");
    expect(shown(3)).toEqual(["you", "ready"]);
    expect(row(4).textContent).toContain(t("setup.seats.free"));
    expect(shown(4)).toEqual(["open"]);
  });
});

describe("taking a seat", () => {
  const FIRST = [
    t("setup.join.free"),
    t("setup.join.ai"),
    t("setup.join.aiNote"),
    t("setup.join.full"),
  ];

  function onlyShown(shown: readonly string[]) {
    for (const text of FIRST) {
      const found =
        screen.queryByRole("button", { name: text }) ??
        screen.queryByText(text);
      expect(found !== null, text).toBe(shown.includes(text));
    }
  }

  it.each([
    {
      name: "a free seat",
      seats: [SAM, null, null, null],
      join: JoinOption.FREE_SEAT,
      shown: [t("setup.join.free")],
    },
    {
      name: "an AI player's seat, with its note",
      seats: [SAM, ai(), KIM, LEE],
      join: JoinOption.AI_SEAT,
      shown: [t("setup.join.ai"), t("setup.join.aiNote")],
    },
    {
      name: "no seat of a full game",
      seats: [SAM, KIM, LEE, ROBIN],
      join: JoinOption.FULL,
      shown: [t("setup.join.full")],
    },
  ])("offers $name", async ({ seats, join, shown }) => {
    const room = setup();
    await room.show(pregameGame({ seats, join }));
    await screen.findByText(t("setup.kicker"));
    onlyShown(shown);
    expect(maybeButton(t("setup.ready.mark"))).toBeNull();
  });
});

describe("ready and start", () => {
  const CASES = [
    {
      name: "every seat is filled and ready",
      seats: [SAM, KIM, ai(), ai()],
      ready: [Seat.SEAT_1, Seat.SEAT_2],
      enabled: true,
    },
    {
      name: "a seat is free and the rest are ready",
      seats: [SAM, KIM, ai(), null],
      ready: [Seat.SEAT_1, Seat.SEAT_2],
      enabled: false,
    },
    {
      name: "every seat is filled and one is not ready",
      seats: [SAM, KIM, ai(), ai()],
      ready: [Seat.SEAT_1],
      enabled: false,
    },
  ] as const;

  it.each(CASES)(
    "gives the host a start button, enabled as $enabled when $name",
    async ({ seats, ready, enabled }) => {
      const room = setup();
      await room.show(
        pregameGame({
          seats: [...seats],
          ready: [...ready],
          viewer: Seat.SEAT_1,
        }),
      );
      await screen.findByText(t("setup.ready.title"));
      expect(button(t("setup.start.button")).disabled).toBe(!enabled);
    },
  );

  it("shows the start button to the host alone", async () => {
    const room = setup();
    const full = (options: { viewer?: Seat }) =>
      pregameGame({
        seats: [SAM, KIM, ai(), ai()],
        ready: [Seat.SEAT_1, Seat.SEAT_2],
        hostUserId: 1,
        ...options,
      });
    await room.show(full({ viewer: Seat.SEAT_2 }));
    await screen.findByText(t("setup.ready.title"));
    expect(maybeButton(t("setup.start.button"))).toBeNull();

    await room.show(full({}));
    expect(maybeButton(t("setup.start.button"))).toBeNull();

    await room.show(full({ viewer: Seat.SEAT_1 }));
    expect(maybeButton(t("setup.start.button"))).not.toBeNull();
  });
});

describe("the host's AI panel", () => {
  const HOST = () =>
    pregameGame({
      seats: [
        SAM,
        ai(undefined, { displayName: "Bruno" }),
        null,
        ai(undefined, { displayName: "Dario" }),
      ],
      viewer: Seat.SEAT_1,
    });

  it("lists each AI seat with its number and name", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    const panel = aiPanel();
    expect(panel.getByText(t("setup.seats.seat", { n: 2 }))).toBeTruthy();
    expect(panel.getByText("Bruno")).toBeTruthy();
    expect(panel.getByText(t("setup.seats.seat", { n: 4 }))).toBeTruthy();
    expect(panel.getByText("Dario")).toBeTruthy();
    expect(panel.queryByText(t("setup.ai.none"))).toBeNull();
  });

  it("is not shown to a player who is not the host", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, KIM, ai(), null],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.ai.notHost"));
    expect(maybeButton(t("setup.ai.add"))).toBeNull();
    expect(maybeButton(t("setup.ai.remove", { n: 3 }))).toBeNull();
    expect(screen.queryAllByRole("combobox")).toHaveLength(0);
  });
});

describe("removing a player", () => {
  it("gives the host a button on each other human's row alone", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, KIM, ai(), null],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.kicker"));

    expect(within(row(1)).queryAllByRole("button")).toHaveLength(0);
    expect(within(row(3)).queryAllByRole("button")).toHaveLength(0);
    expect(within(row(4)).queryAllByRole("button")).toHaveLength(0);
    expect(within(row(2)).getAllByRole("button")).toHaveLength(1);
  });

  it("gives nobody else a remove button", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, KIM, LEE, ai()],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.kicker"));
    for (const n of [1, 2, 3, 4]) {
      expect(within(row(n)).queryAllByRole("button")).toHaveLength(0);
    }
  });
});

describe("leaving and deleting", () => {
  it("sends a viewer with no seat home on Leave, calling nothing", async () => {
    const room = setup();
    await room.show(pregameGame({}));
    await screen.findByText(t("setup.kicker"));
    const before = room.server.received.length;

    press(t("room.leave.button"));
    await settled();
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
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it.each([
    {
      name: "the host",
      user: aUser(),
      game: () => pregameGame({ viewer: Seat.SEAT_1 }),
      shown: true,
    },
    {
      name: "a seated player who is not the host",
      user: aUser(),
      game: () => GUEST(),
      shown: false,
    },
    {
      name: "an admin who is a seated player and not the host",
      user: aUser({ admin: true }),
      game: () => GUEST(),
      shown: true,
    },
  ])("shows the delete button to $name: $shown", async (c) => {
    const room = setup({ user: c.user });
    await room.show(c.game());
    await screen.findByText(t("setup.kicker"));

    expect(
      screen.queryAllByRole("button", { name: t("room.delete.button") }),
    ).toHaveLength(c.shown ? 1 : 0);
  });
});
