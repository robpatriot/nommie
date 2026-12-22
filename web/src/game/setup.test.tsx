// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  AiDifficulty,
  JoinOption,
  Seat,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import type {
  AddAIRequest,
  JoinGameRequest,
  RemoveAIRequest,
  RemovePlayerRequest,
  SetReadyRequest,
  StartGameRequest,
  TakeAISeatRequest,
} from "../gen/nommie/v1/game_service_pb";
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

afterEach(() => {
  Reflect.deleteProperty(navigator, "clipboard");
});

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
    /** The requests of one procedure the server received. */
    requests: <T,>(procedure: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${procedure}`))
        .map((call) => call.message as T),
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

const rowCount = () =>
  within(sectionOf(t("setup.seats.title"))).getByRole("list").children.length;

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
  it("shows the game's name under the kicker, and the description", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));

    const heading = await screen.findByRole("heading", {
      level: 1,
      name: "Sam’s game",
    });
    const kicker = screen.getByText(t("setup.kicker"));
    expect(
      heading.compareDocumentPosition(kicker) &
        Node.DOCUMENT_POSITION_PRECEDING,
    ).toBeTruthy();
    const description = screen.getByText(t("setup.description"));
    expect(
      heading.compareDocumentPosition(description) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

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
  const DESCRIPTIONS = {
    total: t("setup.stats.total.description"),
    ai: t("setup.stats.ai.description"),
    ready: t("setup.stats.ready.description"),
  };

  function card(which: Card) {
    const parent = screen.getByText(LABELS[which]).parentElement;
    if (!parent) throw new Error("no card");
    return within(parent);
  }

  it.each([
    {
      name: "a game with an AI player and a free seat",
      game: () =>
        pregameGame({
          seats: [SAM, ai(), KIM, null],
          ready: [Seat.SEAT_1],
          viewer: Seat.SEAT_1,
        }),
      figures: { total: "3/4", ai: "1", ready: "2/4" },
    },
    {
      name: "a full table of AI players and one human, who is ready",
      game: () =>
        pregameGame({
          seats: [SAM, ai(), ai(), ai()],
          ready: [Seat.SEAT_1],
          viewer: Seat.SEAT_1,
        }),
      figures: { total: "4/4", ai: "3", ready: "4/4" },
    },
    {
      name: "a lone human who is not ready",
      game: () => pregameGame({ viewer: Seat.SEAT_1 }),
      figures: { total: "1/4", ai: "0", ready: "0/4" },
    },
  ])("count $name", async ({ game, figures }) => {
    const room = setup();
    await room.show(game());
    await screen.findByText(t("setup.kicker"));

    for (const which of ["total", "ai", "ready"] as const) {
      expect(card(which).getByText(figures[which])).toBeTruthy();
      expect(card(which).getByText(DESCRIPTIONS[which])).toBeTruthy();
    }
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

  it("count over the seats sent, and show a row for each", async () => {
    const game = pregameGame({
      seats: [SAM, ai(), null, null],
      viewer: Seat.SEAT_1,
    });
    if (game.state.case !== "pregame") throw new Error("not a pregame");
    game.state.value.seats = game.state.value.seats.slice(0, 3);
    const room = setup();
    await room.show(game);
    await screen.findByText(t("setup.kicker"));

    expect(card("total").getByText("2/3")).toBeTruthy();
    expect(card("ready").getByText("1/3")).toBeTruthy();
    expect(rowCount()).toBe(3);
  });
});

describe("the status line", () => {
  const list = (names: string[]) =>
    new Intl.ListFormat("en-GB", { type: "conjunction" }).format(names);

  it.each([
    {
      name: "the number of free seats, for two",
      game: () => pregameGame({ viewer: Seat.SEAT_1 }),
      text: () => t("setup.status.players", { n: 3 }),
    },
    {
      name: "the number of free seats, for one",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, LEE, null],
          ready: [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3],
          viewer: Seat.SEAT_1,
        }),
      text: () => t("setup.status.players", { n: 1 }),
    },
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
      name: "others, when the viewer is ready",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, LEE, ai()],
          ready: [Seat.SEAT_1],
          viewer: Seat.SEAT_1,
        }),
      text: () =>
        t("setup.status.notReady", {
          viewer: "other",
          n: 2,
          names: list(["Kim", "Lee"]),
        }),
    },
    {
      name: "others, for a viewer with no seat",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, ai(), ai()],
          ready: [Seat.SEAT_1],
        }),
      text: () =>
        t("setup.status.notReady", { viewer: "other", n: 1, names: "Kim" }),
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
    {
      name: "the host to start, for a viewer with no seat",
      game: () =>
        pregameGame({
          seats: [SAM, KIM, ai(), ai()],
          ready: [Seat.SEAT_1, Seat.SEAT_2],
          hostUserId: 2,
        }),
      text: () => t("setup.status.host", { name: "Kim" }),
    },
  ])("says $name", async ({ game, text }) => {
    const room = setup();
    await room.show(game());
    await screen.findByText(t("setup.kicker"));
    expect(screen.getAllByText(text())).toHaveLength(1);
  });

  it("numbers a repeated name as the table does, in the names and the host", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, human(2, "Sam"), human(3, "Sam"), ai()],
        ready: [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.status.host", { name: "Sam (2)" }));

    await room.show(
      pregameGame({
        seats: [SAM, human(2, "Sam"), human(3, "Sam"), ai()],
        ready: [Seat.SEAT_1],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
    );
    expect(
      screen.getByText(
        t("setup.status.notReady", {
          viewer: "other",
          n: 2,
          names: list(["Sam (2)", "Sam (3)"]),
        }),
      ),
    ).toBeTruthy();
  });
});

describe("the seat list", () => {
  const MIXED = () =>
    pregameGame({
      seats: [SAM, ai(), KIM, null],
      ready: [Seat.SEAT_3],
      hostUserId: 1,
      viewer: Seat.SEAT_3,
    });

  it("has four rows in seat order, each headed with its number", async () => {
    const room = setup();
    await room.show(MIXED());
    await screen.findByText(t("setup.kicker"));

    expect(rowCount()).toBe(4);
    for (const n of [1, 2, 3, 4]) {
      expect(row(n).textContent).toContain(t("setup.seats.seat", { n }));
    }
  });

  it("shows a human who is not ready, the host, as no one's seat", async () => {
    const room = setup();
    await room.show(MIXED());
    await screen.findByText(t("setup.kicker"));

    const first = within(row(1));
    expect(row(1).textContent).toContain("Sam");
    expect(first.getByText(t("setup.seats.notReady"))).toBeTruthy();
    expect(first.getByText(t("setup.seats.host"))).toBeTruthy();
    expect(row(1).textContent).not.toContain(t("table.you"));
  });

  it("shows an AI player with the name the server drew, its marker, and as ready", async () => {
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

    const second = within(row(2));
    expect(row(2).textContent).toContain("Marvin");
    expect(row(2).textContent).not.toContain("Bruno");
    expect(row(2).textContent).toContain(t("table.ai"));
    expect(second.getByText(t("setup.seats.ready"))).toBeTruthy();
    expect(second.queryByText(t("setup.seats.notReady"))).toBeNull();
    expect(second.queryByText(t("setup.seats.host"))).toBeNull();
  });

  it("marks the viewer's own seat, with the you marker", async () => {
    const room = setup();
    await room.show(MIXED());
    await screen.findByText(t("setup.kicker"));

    const third = within(row(3));
    expect(row(3).textContent).toContain("Kim");
    expect(row(3).textContent).toContain(t("table.you"));
    expect(third.getByText(t("setup.seats.ready"))).toBeTruthy();
    expect(third.queryByText(t("setup.seats.host"))).toBeNull();
  });

  it("has no Human player, AI player or Your seat pill on any seat card", async () => {
    const room = setup();
    await room.show(MIXED());
    await screen.findByText(t("setup.kicker"));

    for (const text of ["Human player", "AI player", "Your seat"]) {
      expect(screen.queryByText(text)).toBeNull();
    }
    // The pills that stay: the host's and the open seat's.
    expect(screen.getAllByText(t("setup.seats.host"))).toHaveLength(1);
    expect(screen.getAllByText(t("setup.seats.open"))).toHaveLength(1);
  });

  it("shows a free seat as waiting and open, with neither ready nor not ready", async () => {
    const room = setup();
    await room.show(MIXED());
    await screen.findByText(t("setup.kicker"));

    const fourth = within(row(4));
    expect(fourth.getByText(t("setup.seats.free"))).toBeTruthy();
    expect(fourth.getByText(t("setup.seats.open"))).toBeTruthy();
    expect(fourth.queryByText(t("setup.seats.ready"))).toBeNull();
    expect(fourth.queryByText(t("setup.seats.notReady"))).toBeNull();
    expect(fourth.queryByText(t("setup.seats.host"))).toBeNull();
  });

  it("marks the host on no seat when no human is the host", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai("Zed"), null, null],
        hostUserId: 99,
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.kicker"));
    expect(screen.queryAllByText(t("setup.seats.host"))).toHaveLength(0);
  });

  it("names a repeated name as the table does, in the rows and the buttons", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [
          human(1, "Bruno"),
          ai(undefined, { displayName: "Bruno" }),
          human(2, "Bruno"),
          null,
        ],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.kicker"));

    expect(row(1).textContent).toContain("Bruno");
    expect(row(1).textContent).not.toContain("(");
    expect(row(3).textContent).toContain("Bruno (2)");
    expect(row(2).textContent).toContain("Bruno (3)");
    expect(button(t("setup.seats.remove", { name: "Bruno (2)" }))).toBeTruthy();
    expect(aiPanel().getByText("Bruno (3)")).toBeTruthy();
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

  it("offers a free seat, which calls JoinGame on the game's version", async () => {
    const room = setup();
    await room.show(pregameGame({ join: JoinOption.FREE_SEAT }));
    await screen.findByText(t("setup.kicker"));
    onlyShown([t("setup.join.free")]);
    expect(room.requests("JoinGame")).toHaveLength(0);
    expect(room.requests("TakeAISeat")).toHaveLength(0);

    press(t("setup.join.free"));
    await settled();
    const calls = room.requests<JoinGameRequest>("JoinGame");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.gameId).toBe(7n);
    expect(room.requests("TakeAISeat")).toHaveLength(0);
  });

  it("offers an AI player's seat with its note, which calls TakeAISeat", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), KIM, LEE],
        join: JoinOption.AI_SEAT,
      }),
    );
    await screen.findByText(t("setup.kicker"));
    onlyShown([t("setup.join.ai"), t("setup.join.aiNote")]);

    press(t("setup.join.ai"));
    await settled();
    const calls = room.requests<TakeAISeatRequest>("TakeAISeat");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.gameId).toBe(7n);
    expect(room.requests("JoinGame")).toHaveLength(0);
  });

  it("says a full game is full, with no button", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, KIM, LEE, ROBIN],
        join: JoinOption.FULL,
      }),
    );
    await screen.findByText(t("setup.kicker"));
    onlyShown([t("setup.join.full")]);
  });

  it.each([
    ["unspecified", JoinOption.UNSPECIFIED],
    ["not offered", JoinOption.NOT_OFFERED],
  ])("offers nothing for a join option that is %s", async (_name, join) => {
    const room = setup();
    await room.show(pregameGame({ join }));
    await screen.findByText(t("setup.kicker"));
    onlyShown([]);
  });

  it.each([
    JoinOption.FREE_SEAT,
    JoinOption.AI_SEAT,
    JoinOption.FULL,
    JoinOption.NOT_OFFERED,
  ])("shows no ready button to a viewer with no seat (%s)", async (join) => {
    const room = setup();
    await room.show(pregameGame({ join }));
    await screen.findByText(t("setup.kicker"));

    expect(screen.queryByText(t("setup.ready.title"))).toBeNull();
    expect(maybeButton(t("setup.ready.mark"))).toBeNull();
    expect(maybeButton(t("setup.ready.unmark"))).toBeNull();
    expect(room.requests("JoinGame")).toHaveLength(0);
  });

  it("offers a seated viewer no way to take a seat", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.kicker"));
    onlyShown([]);
  });
});

describe("ready and start", () => {
  it("shows a seated viewer the ready panel, which marks them ready", async () => {
    const room = setup();
    await room.show(GUEST());
    await screen.findByText(t("setup.ready.title"));
    expect(screen.getByText(t("setup.ready.description"))).toBeTruthy();
    expect(maybeButton(t("setup.ready.unmark"))).toBeNull();

    press(t("setup.ready.mark"));
    await settled();
    const calls = room.requests<SetReadyRequest>("SetReady");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.ready).toBe(true);
    expect(calls[0]?.gameId).toBe(7n);
  });

  it("offers to unmark a viewer who is ready, which marks them not ready", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, KIM, null, null],
        ready: [Seat.SEAT_1],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.ready.title"));
    expect(maybeButton(t("setup.ready.mark"))).toBeNull();

    press(t("setup.ready.unmark"));
    await settled();
    const calls = room.requests<SetReadyRequest>("SetReady");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.ready).toBe(false);
  });

  it("keeps nothing locally: the button follows the snapshot alone", async () => {
    const room = setup();
    await room.show(GUEST());
    await screen.findByText(t("setup.ready.title"));

    press(t("setup.ready.mark"));
    await settled();
    // The call succeeded, but the game has not changed.
    expect(maybeButton(t("setup.ready.mark"))).not.toBeNull();
    expect(maybeButton(t("setup.ready.unmark"))).toBeNull();

    await room.show(
      pregameGame({
        seats: [SAM, KIM, null, null],
        ready: [Seat.SEAT_1],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
    );
    expect(maybeButton(t("setup.ready.unmark"))).not.toBeNull();
    expect(maybeButton(t("setup.ready.mark"))).toBeNull();

    await room.show(GUEST());
    expect(maybeButton(t("setup.ready.mark"))).not.toBeNull();
  });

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
    {
      name: "a seat is free and one is not ready",
      seats: [SAM, KIM, null, null],
      ready: [],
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

  it("calls StartGame from the start button", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, KIM, ai(), ai()],
        ready: [Seat.SEAT_1, Seat.SEAT_2],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.ready.title"));
    press(t("setup.start.button"));
    await settled();

    const calls = room.requests<StartGameRequest>("StartGame");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.gameId).toBe(7n);
  });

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

  it("summarises the AI players and filled seats, and the open seats", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    expect(
      screen.getByText(t("setup.ai.summary", { ai: 2, filled: 3 })),
    ).toBeTruthy();
    expect(screen.getByText(t("setup.ai.open", { n: 1 }))).toBeTruthy();
  });

  it("says all seats are filled when none is free", async () => {
    const room = setup();
    await room.show(
      pregameGame({ seats: [SAM, ai(), KIM, ai()], viewer: Seat.SEAT_1 }),
    );
    await screen.findByText(t("setup.ai.title"));

    expect(screen.getByText(t("setup.ai.open", { n: 0 }))).toBeTruthy();
    expect(button(t("setup.ai.add")).disabled).toBe(true);
  });

  it("adds a Reckoner, strong AI player with the add button, enabled while a seat is free", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));
    expect(button(t("setup.ai.add")).disabled).toBe(false);

    press(t("setup.ai.add"));
    await settled();
    const calls = room.requests<AddAIRequest>("AddAI");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.gameId).toBe(7n);
    expect(calls[0]?.personality).toBe("reckoner");
    expect(calls[0]?.difficulty).toBe(AiDifficulty.STRONG);
  });

  it("lists each AI seat with its number and name, and removes it by seat", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    const panel = aiPanel();
    expect(panel.getByText(t("setup.seats.seat", { n: 2 }))).toBeTruthy();
    expect(panel.getByText("Bruno")).toBeTruthy();
    expect(panel.getByText(t("setup.seats.seat", { n: 4 }))).toBeTruthy();
    expect(panel.getByText("Dario")).toBeTruthy();
    expect(panel.queryByText(t("setup.ai.none"))).toBeNull();

    press(t("setup.ai.remove", { n: 4 }));
    await settled();
    const calls = room.requests<RemoveAIRequest>("RemoveAI");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.seat).toBe(Seat.SEAT_4);
    expect(calls[0]?.gameId).toBe(7n);
  });

  it("says there are no AI players when none is seated", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.ai.title"));

    expect(screen.getByText(t("setup.ai.none"))).toBeTruthy();
    expect(maybeButton(t("setup.ai.remove", { n: 2 }))).toBeNull();
  });

  it("has a menu of personality on each AI row, and none of difficulty", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));
    // HOST() seats two AI players, at seats 2 and 4.
    expect(screen.queryAllByRole("combobox")).toHaveLength(2);
    expect(screen.queryAllByRole("listbox")).toHaveLength(0);
    expect(screen.queryAllByRole("menu")).toHaveLength(0);
    expect(screen.queryAllByRole("slider")).toHaveLength(0);
    expect(screen.queryAllByRole("radio")).toHaveLength(0);
  });

  it.each([
    ["a seated player", () => GUEST()],
    [
      "a viewer with no seat",
      () =>
        pregameGame({
          seats: [SAM, ai(), null, null],
          hostUserId: 1,
        }),
    ],
  ])("shows %s the line for non-hosts, and no controls", async (_n, game) => {
    const room = setup();
    await room.show(game());
    await screen.findByText(t("setup.ai.notHost"));

    expect(screen.queryByText(t("setup.ai.title"))).toBeNull();
    expect(maybeButton(t("setup.ai.add"))).toBeNull();
    expect(maybeButton(t("setup.ai.remove", { n: 2 }))).toBeNull();
    expect(screen.queryByText(t("setup.ai.none"))).toBeNull();
  });
});

describe("removing a player", () => {
  it("gives the host a button on each other human's row, which calls RemovePlayer", async () => {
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

    press(t("setup.seats.remove", { name: "Kim" }));
    await settled();
    const calls = room.requests<RemovePlayerRequest>("RemovePlayer");
    expect(calls).toHaveLength(1);
    expect(calls[0]?.userId).toBe(2n);
    expect(calls[0]?.gameId).toBe(7n);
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

    await room.show(
      pregameGame({ seats: [SAM, KIM, LEE, ai()], hostUserId: 2 }),
    );
    for (const n of [1, 2, 3, 4]) {
      expect(within(row(n)).queryAllByRole("button")).toHaveLength(0);
    }
  });
});

describe("the invite link, leaving and deleting", () => {
  it.each([
    ["host", () => pregameGame({ viewer: Seat.SEAT_1 })],
    ["guest", () => GUEST()],
    ["visitor", () => pregameGame({})],
  ])("shows the %s the quick actions, with a copy button", async (_n, game) => {
    const room = setup();
    await room.show(game());
    await screen.findByRole("heading", { name: t("setup.actions.title") });
    expect(maybeButton(t("setup.actions.copy"))).not.toBeNull();
    expect(maybeButton(t("room.leave.button"))).not.toBeNull();
  });

  it("copies the page's address and says so", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.kicker"));

    press(t("setup.actions.copy"));
    await settled();
    expect(writeText).toHaveBeenCalledExactlyOnceWith(window.location.href);
    expect(screen.getByText(t("notice.linkCopied"))).toBeTruthy();
    expect(screen.queryByText(t("notice.linkNotCopied"))).toBeNull();
  });

  it("says so when the clipboard refuses", async () => {
    const writeText = vi.fn(() => Promise.reject(new Error("denied")));
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.kicker"));

    press(t("setup.actions.copy"));
    await settled();
    expect(screen.getByText(t("notice.linkNotCopied"))).toBeTruthy();
    expect(screen.queryByText(t("notice.linkCopied"))).toBeNull();
  });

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

  it("opens the leave dialog for a seated viewer", async () => {
    const room = setup();
    await room.show(GUEST());
    await screen.findByText(t("setup.kicker"));

    press(t("room.leave.button"));
    expect(
      screen.getByRole("dialog", { name: t("room.leave.title") }),
    ).toBeTruthy();
    expect(room.history.location.pathname).toBe("/games/7");
    expect(room.requests("LeaveGame")).toHaveLength(0);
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
      name: "a viewer with no seat",
      user: aUser(),
      game: () => pregameGame({}),
      shown: false,
    },
    {
      name: "an admin who is a seated player and not the host",
      user: aUser({ admin: true }),
      game: () => GUEST(),
      shown: true,
    },
    {
      name: "an admin with no seat",
      user: aUser({ admin: true }),
      game: () => pregameGame({}),
      shown: true,
    },
    {
      name: "an admin who is the host",
      user: aUser({ admin: true }),
      game: () => pregameGame({ viewer: Seat.SEAT_1 }),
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

  it("opens the delete dialog from the delete button", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.kicker"));

    press(t("room.delete.button"));
    expect(
      screen.getByRole("dialog", { name: t("room.delete.title") }),
    ).toBeTruthy();
    expect(room.requests("DeleteGame")).toHaveLength(0);
  });
});
