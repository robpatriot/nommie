// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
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
  DeleteGameRequest,
  JoinGameRequest,
  TakeAISeatRequest,
  TakeSeatBackRequest,
} from "../gen/nommie/v1/game_service_pb";
import { FIRST_RETRY_MS, INDICATOR_DELAY_MS } from "../live/timings";
import {
  driveStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { FAKE_CLOCK_START_MS, settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import {
  ai,
  biddingGame,
  human,
  playingGame,
  pregameGame,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const TRACE_ID = "fedcba9876543210fedcba9876543210";
const ME = human(1, "Ada");
const KIM = human(2, "Kim");
const NAME = "Table";

interface Entry {
  readonly id: bigint;
  readonly name: string;
  readonly host?: number;
  readonly seats?: readonly (Occupant | null)[];
  readonly join?: JoinOption;
}

function entry(e: Entry) {
  return {
    gameId: e.id,
    name: e.name,
    started: false,
    hostUserId: BigInt(e.host ?? 0),
    seats: Array.from(
      { length: 4 },
      (_, index) => e.seats?.[index] ?? create(OccupantSchema, {}),
    ),
    join: e.join ?? JoinOption.FREE_SEAT,
    createdAt: timestampFromMs(FAKE_CLOCK_START_MS),
  };
}

/** A game to join, with a free seat. */
const JOINABLE: Entry = { id: 7n, name: NAME, seats: [KIM], host: 2 };
/** A game to join whose only open seat is an AI player's. */
const AI_SEAT: Entry = {
  id: 7n,
  name: NAME,
  seats: [KIM, ai(), ai(), ai()],
  host: 2,
  join: JoinOption.AI_SEAT,
};
/** A game of the person's, whose seat an AI player took. */
const AWAY: Entry = { id: 7n, name: NAME, seats: [KIM, ai("Ada")], host: 2 };
/** A game of the person's, who is its host and sits at it. */
const HOSTED: Entry = { id: 7n, name: NAME, seats: [ME, KIM], host: 1 };

type Answer = () => Promise<{ version: bigint }> | { version: bigint };

interface Deferred {
  readonly promise: Promise<{ version: bigint }>;
  readonly resolve: () => void;
}

function deferred(): Deferred {
  let resolve: () => void = () => undefined;
  const promise = new Promise<{ version: bigint }>((res) => {
    resolve = () => {
      res({ version: 6n });
    };
  });
  return { promise, resolve };
}

/** A snapshot of game 7, named as the card is, unless told another. */
function snap(
  game: GameSnapshot,
  options: { version?: bigint; name?: string } = {},
): GameSnapshot {
  game.version = options.version ?? 5n;
  game.name = options.name ?? NAME;
  return game;
}

const freeSeat = () => snap(pregameGame({ seats: [KIM, null, null, null] }));
const aiSeat = () =>
  snap(
    pregameGame({
      seats: [KIM, ai(), ai(), ai()],
      join: JoinOption.AI_SEAT,
    }),
  );

function setup() {
  const lobby: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const answers: Record<"joinGame" | "takeAISeat" | "takeSeatBack", Answer> & {
    deleteGame: () => Promise<object> | object;
  } = {
    joinGame: () => ({ version: 6n }),
    takeAISeat: () => ({ version: 6n }),
    takeSeatBack: () => ({ version: 6n }),
    deleteGame: () => ({}),
  };
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      joinGame: () => answers.joinGame(),
      takeAISeat: () => answers.takeAISeat(),
      takeSeatBack: () => answers.takeSeatBack(),
      deleteGame: () => answers.deleteGame(),
    },
    lobby: { watchLobby: lobby.handler, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server });

  const s = {
    ...app,
    server,
    lobby,
    users,
    games,
    answers,
    async settled() {
      await act(async () => {
        await settle();
      });
    },
    async advance(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    /** Opens the lobby with the games given. */
    async show(lists: {
      mine?: readonly Entry[];
      join?: readonly Entry[];
      watch?: readonly Entry[];
    }) {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
        expect(lobby.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: { case: "waitingGames", value: { gameIds: [], token: "w" } },
        });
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
    /** Sends a game on the game stream opened last. */
    async send(game: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBeGreaterThan(0);
      });
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    async streamOpened() {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
    },
    /** The requests the server received of one method. */
    requests: <T,>(method: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${method}`))
        .map((call) => call.message as T),
    /** Every call of an action, of any method. */
    actions: () =>
      server.received
        .map((call) => call.procedure.split("/").at(-1) ?? "")
        .filter((method) =>
          [
            "JoinGame",
            "TakeAISeat",
            "TakeSeatBack",
            "DeleteGame",
            "CreateGame",
          ].includes(method),
        ),
    pathname: () => app.history.location.pathname,
  };
  return s;
}

type Setup = ReturnType<typeof setup>;

const card = () => screen.getByRole("article", { name: NAME });
const inCard = (label: string) =>
  within(card()).getByRole<HTMLButtonElement>("button", { name: label });
const maybeInCard = (label: string) =>
  within(card()).queryByRole<HTMLButtonElement>("button", { name: label });
const press = (label: string) => {
  fireEvent.click(inCard(label));
};
const JOIN = t("lobby.actions.join");
const REJOIN = t("lobby.actions.rejoin");
const DELETE = t("lobby.actions.delete");
const confirmDialog = () =>
  screen.getByRole("dialog", { name: t("room.delete.title") });
const keepIt = () =>
  within(confirmDialog()).getByRole<HTMLButtonElement>("button", {
    name: t("room.delete.cancel"),
  });
const confirmDelete = () =>
  within(confirmDialog()).getByRole<HTMLButtonElement>("button", {
    name: t("room.delete.confirm"),
  });
const noDialog = () => screen.queryByRole("dialog") === null;
const notices = (key: "gameDeleted" | "notJoinable", name = NAME) =>
  screen.queryAllByText(t(`notice.${key}`, { name }));
const allButtons = () => screen.getAllByRole<HTMLButtonElement>("button");

/** Opens the lobby with one card, and presses its button. */
async function pressed(
  list: "mine" | "join",
  e: Entry,
  label: string,
): Promise<Setup> {
  const s = setup();
  await s.show({ [list]: [e] });
  press(label);
  await s.settled();
  return s;
}

describe("Join", () => {
  it("opens the game's stream, and calls nothing until its first snapshot", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    expect(s.games.requests).toHaveLength(1);
    expect(s.games.requests[0]?.gameId).toBe(7n);
    expect(s.actions()).toEqual([]);
  });

  it("calls JoinGame with the snapshot's version when a seat is free", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    await s.send(freeSeat());
    expect(s.requests<JoinGameRequest>("JoinGame")).toHaveLength(1);
    expect(s.requests<JoinGameRequest>("JoinGame")[0]).toMatchObject({
      gameId: 7n,
      version: 5n,
    });
    expect(s.actions()).toEqual(["JoinGame"]);
  });

  it("uses the version of the snapshot, whatever the card said", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    await s.send(
      snap(pregameGame({ seats: [KIM, null, null, null] }), { version: 41n }),
    );
    expect(s.requests<JoinGameRequest>("JoinGame")[0]?.version).toBe(41n);
  });

  it("calls TakeAISeat with the snapshot's version when the seat is an AI player's", async () => {
    const s = await pressed("join", AI_SEAT, JOIN);
    await s.send(aiSeat());
    expect(s.requests<TakeAISeatRequest>("TakeAISeat")).toHaveLength(1);
    expect(s.requests<TakeAISeatRequest>("TakeAISeat")[0]).toMatchObject({
      gameId: 7n,
      version: 5n,
    });
    expect(s.actions()).toEqual(["TakeAISeat"]);
  });

  it("acts on the snapshot, not the card: a game the card showed with a free seat but the snapshot shows with an AI player's calls TakeAISeat", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    await s.send(aiSeat());
    expect(s.actions()).toEqual(["TakeAISeat"]);
  });

  it("calls nothing and goes to the game when the viewer already holds a seat", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    await s.send(
      snap(
        pregameGame({
          seats: [KIM, ME, null, null],
          viewer: Seat.SEAT_2,
        }),
      ),
    );
    await s.settled();
    expect(s.actions()).toEqual([]);
    expect(s.pathname()).toBe("/games/7");
    expect(notices("notJoinable")).toHaveLength(0);
  });

  describe("when the game is no longer open", () => {
    const full = () =>
      snap(
        pregameGame({
          seats: [KIM, human(3, "Lee"), human(4, "Sam"), human(5, "Joe")],
          join: JoinOption.FULL,
        }),
      );
    const started = () =>
      snap(
        playingGame({
          seats: [KIM, human(3, "Lee"), human(4, "Sam"), human(5, "Joe")],
        }),
      );

    it.each([
      ["full", full],
      ["started", started],
    ])(
      "calls nothing, raises the notice and stays in the lobby when the game is %s",
      async (_what, game) => {
        const s = await pressed("join", JOINABLE, JOIN);
        await s.send(game());
        await s.settled();
        expect(s.actions()).toEqual([]);
        expect(notices("notJoinable")).toHaveLength(1);
        expect(s.pathname()).toBe("/");
        expect(screen.queryByRole("alert")).toBeNull();
      },
    );

    it("names the game in the notice by the snapshot's name", async () => {
      const s = await pressed("join", JOINABLE, JOIN);
      await s.send(
        snap(full().state.case ? full() : full(), { name: "Renamed" }),
      );
      await s.settled();
      expect(notices("notJoinable", "Renamed")).toHaveLength(1);
      expect(notices("notJoinable", NAME)).toHaveLength(0);
    });

    it("lets the person press again, the buttons being live", async () => {
      const s = await pressed("join", JOINABLE, JOIN);
      await s.send(full());
      await s.settled();
      expect(inCard(JOIN).disabled).toBe(false);
      expect(inCard(JOIN).textContent).toBe(JOIN);
    });
  });

  describe("when the call succeeds", () => {
    it("goes to the game, which shows without a second stream", async () => {
      const s = await pressed("join", JOINABLE, JOIN);
      await s.send(freeSeat());
      await s.settled();
      expect(s.pathname()).toBe("/games/7");
      expect(await screen.findByText(t("setup.kicker"))).toBeTruthy();
      expect(s.games.requests).toHaveLength(1);
      expect(s.games.open()).toBe(1);
    });

    it("goes to the game after TakeAISeat too, on the one stream", async () => {
      const s = await pressed("join", AI_SEAT, JOIN);
      await s.send(aiSeat());
      await s.settled();
      expect(s.pathname()).toBe("/games/7");
      expect(await screen.findByText(t("setup.kicker"))).toBeTruthy();
      expect(s.games.requests).toHaveLength(1);
    });

    it("keeps the one stream open as the game's room takes over", async () => {
      const s = await pressed("join", JOINABLE, JOIN);
      await s.send(freeSeat());
      await s.settled();
      await s.advance(0);
      expect(s.games.open()).toBe(1);
    });
  });

  describe("when the call fails", () => {
    async function failing(
      list: "join" | "mine",
      e: Entry,
      label: string,
      method: "joinGame" | "takeAISeat" | "takeSeatBack",
      snapshot: GameSnapshot,
    ) {
      const s = setup();
      s.answers[method] = () => {
        throw serverError(ErrorCode.INTERNAL, {}, TRACE_ID);
      };
      await s.show({ [list]: [e] });
      press(label);
      await s.settled();
      await s.send(snapshot);
      await s.settled();
      return s;
    }

    it.each([
      ["Join, to a free seat", "join", JOINABLE, JOIN, "joinGame", freeSeat],
      ["Join, to an AI seat", "join", AI_SEAT, JOIN, "takeAISeat", aiSeat],
      [
        "Rejoin",
        "mine",
        AWAY,
        REJOIN,
        "takeSeatBack",
        () =>
          snap(biddingGame({ awayFrom: Seat.SEAT_2, canTakeSeatBack: true })),
      ],
    ] as const)(
      "raises an error toast, stays in the lobby, sends nothing again and works the buttons again: %s",
      async (_what, list, e, label, method, snapshot) => {
        const s = await failing(list, e, label, method, snapshot());
        expect(s.pathname()).toBe("/");
        const alert = screen.getByRole("alert");
        expect(alert.textContent).toContain(t("errors.INTERNAL"));
        expect(alert.textContent).toContain(TRACE_ID);

        await s.advance(60_000);
        expect(s.actions()).toHaveLength(1);
        expect(inCard(label).disabled).toBe(false);
        expect(inCard(label).textContent).toBe(label);
      },
    );

    it("raises no toast for UNAUTHENTICATED, which the session handles", async () => {
      const s = setup();
      s.answers.joinGame = () => {
        throw serverError(ErrorCode.UNAUTHENTICATED);
      };
      await s.show({ join: [JOINABLE] });
      press(JOIN);
      await s.settled();
      await s.send(freeSeat());
      await s.settled();
      expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
      expect(screen.queryByRole("alert")).toBeNull();
    });
  });
});

describe("Rejoin", () => {
  const takeBack = () =>
    snap(biddingGame({ awayFrom: Seat.SEAT_2, canTakeSeatBack: true }));
  const noTakeBack = () =>
    snap(biddingGame({ awayFrom: Seat.SEAT_2, canTakeSeatBack: false }));

  it("opens the game's stream, and calls nothing until its first snapshot", async () => {
    const s = await pressed("mine", AWAY, REJOIN);
    expect(s.games.requests).toHaveLength(1);
    expect(s.games.requests[0]?.gameId).toBe(7n);
    expect(s.actions()).toEqual([]);
  });

  it("calls TakeSeatBack with the snapshot's version when the seat can be taken back", async () => {
    const s = await pressed("mine", AWAY, REJOIN);
    await s.send(takeBack());
    expect(s.requests<TakeSeatBackRequest>("TakeSeatBack")).toHaveLength(1);
    expect(s.requests<TakeSeatBackRequest>("TakeSeatBack")[0]).toMatchObject({
      gameId: 7n,
      version: 5n,
    });
    expect(s.actions()).toEqual(["TakeSeatBack"]);
  });

  it("goes to the game, on the one stream, when the call succeeds", async () => {
    const s = await pressed("mine", AWAY, REJOIN);
    await s.send(takeBack());
    await s.settled();
    expect(s.pathname()).toBe("/games/7");
    expect(s.games.requests).toHaveLength(1);
    expect(s.games.open()).toBe(1);
    expect(
      await screen.findByRole("list", { name: t("table.seats") }),
    ).toBeTruthy();
  });

  it("calls nothing and goes to the game when the seat cannot be taken back", async () => {
    const s = await pressed("mine", AWAY, REJOIN);
    await s.send(noTakeBack());
    await s.settled();
    expect(s.actions()).toEqual([]);
    expect(s.pathname()).toBe("/games/7");
    expect(s.games.requests).toHaveLength(1);
  });
});

describe("Delete", () => {
  it("opens the game's stream and, at once, the dialog, with the focus on Keep it", async () => {
    const s = setup();
    await s.show({ mine: [HOSTED] });
    press(DELETE);

    expect(confirmDialog()).toBeTruthy();
    expect(
      within(confirmDialog()).getByText(t("room.delete.body")),
    ).toBeTruthy();
    expect(document.activeElement).toBe(keepIt());
    expect(confirmDelete()).toBeTruthy();
    await s.settled();
    expect(s.games.requests).toHaveLength(1);
    expect(s.games.requests[0]?.gameId).toBe(7n);
    expect(s.actions()).toEqual([]);
  });

  it("is not in hand while the dialog is open and unconfirmed: the button reads Delete and no button is disabled", async () => {
    const s = setup();
    await s.show({
      mine: [HOSTED],
      join: [{ ...JOINABLE, id: 8n, name: "Other" }],
    });
    press(DELETE);
    await s.settled();
    await s.send(snap(pregameGame({ seats: [ME, KIM, null, null] })));

    expect(inCard(DELETE).textContent).toBe(DELETE);
    expect(allButtons().every((button) => !button.disabled)).toBe(true);
  });

  describe("by Keep it, Escape or the backdrop", () => {
    const ways: readonly [string, () => void][] = [
      ["Keep it", () => fireEvent.click(keepIt())],
      ["Escape", () => fireEvent.keyDown(confirmDialog(), { key: "Escape" })],
      ["a press on the backdrop", () => fireEvent.click(confirmDialog())],
    ];

    it.each(ways)(
      "%s closes the dialog, calls nothing, closes the stream and returns the focus to Delete",
      async (_way, close) => {
        const s = setup();
        await s.show({ mine: [HOSTED] });
        press(DELETE);
        await s.settled();
        await s.send(snap(pregameGame({ seats: [ME, KIM, null, null] })));

        close();
        await s.advance(0);
        expect(noDialog()).toBe(true);
        expect(s.actions()).toEqual([]);
        expect(s.games.open()).toBe(0);
        expect(document.activeElement).toBe(inCard(DELETE));
      },
    );

    it.each(ways)(
      "%s before any snapshot also closes the stream",
      async (_way, close) => {
        const s = setup();
        await s.show({ mine: [HOSTED] });
        press(DELETE);
        await s.settled();
        close();
        await s.advance(0);
        expect(noDialog()).toBe(true);
        expect(s.games.open()).toBe(0);
        expect(s.actions()).toEqual([]);
      },
    );
  });

  describe("confirming", () => {
    async function dialogOpen() {
      const s = setup();
      await s.show({ mine: [HOSTED] });
      press(DELETE);
      await s.settled();
      return s;
    }

    it("closes the dialog and calls DeleteGame at once with the version of the snapshot held", async () => {
      const s = await dialogOpen();
      await s.send(
        snap(pregameGame({ seats: [ME, KIM, null, null] }), { version: 9n }),
      );
      fireEvent.click(confirmDelete());
      await s.settled();
      expect(noDialog()).toBe(true);
      expect(s.requests<DeleteGameRequest>("DeleteGame")).toHaveLength(1);
      expect(s.requests<DeleteGameRequest>("DeleteGame")[0]).toMatchObject({
        gameId: 7n,
        version: 9n,
      });
    });

    it("calls DeleteGame as soon as the first snapshot arrives, when none is held", async () => {
      const s = await dialogOpen();
      fireEvent.click(confirmDelete());
      await s.settled();
      expect(noDialog()).toBe(true);
      expect(s.actions()).toEqual([]);

      await s.send(
        snap(pregameGame({ seats: [ME, KIM, null, null] }), { version: 4n }),
      );
      await s.settled();
      expect(s.requests<DeleteGameRequest>("DeleteGame")).toHaveLength(1);
      expect(s.requests<DeleteGameRequest>("DeleteGame")[0]).toMatchObject({
        gameId: 7n,
        version: 4n,
      });
    });

    it("has the deletion in hand from the confirming, even before a snapshot", async () => {
      const s = await dialogOpen();
      fireEvent.click(confirmDelete());
      await s.settled();
      expect(inCard(t("lobby.actions.deleting")).disabled).toBe(true);
      expect(maybeInCard(DELETE)).toBeNull();
    });

    it("stays in the lobby with no notice or toast, and closes the stream, when the call succeeds", async () => {
      const s = await dialogOpen();
      await s.send(snap(pregameGame({ seats: [ME, KIM, null, null] })));
      fireEvent.click(confirmDelete());
      await s.settled();
      await s.advance(0);

      expect(s.pathname()).toBe("/");
      expect(screen.queryByRole("alert")).toBeNull();
      expect(notices("gameDeleted")).toHaveLength(0);
      expect(screen.queryByRole("status")).toBeNull();
      expect(s.games.open()).toBe(0);
    });

    it("raises an error toast, stays in the lobby, sends nothing again and works the buttons again, when the call fails", async () => {
      const s = setup();
      s.answers.deleteGame = () => {
        throw serverError(ErrorCode.INTERNAL, {}, TRACE_ID);
      };
      await s.show({ mine: [HOSTED] });
      press(DELETE);
      await s.settled();
      await s.send(snap(pregameGame({ seats: [ME, KIM, null, null] })));
      fireEvent.click(confirmDelete());
      await s.settled();

      expect(s.pathname()).toBe("/");
      const alert = screen.getByRole("alert");
      expect(alert.textContent).toContain(t("errors.INTERNAL"));
      expect(alert.textContent).toContain(TRACE_ID);
      await s.advance(60_000);
      expect(s.requests("DeleteGame")).toHaveLength(1);
      expect(inCard(DELETE).disabled).toBe(false);
      expect(inCard(DELETE).textContent).toBe(DELETE);
    });
  });
});

describe("an action in hand", () => {
  const MIXED = {
    mine: [
      { ...HOSTED, id: 7n, name: "Hosted" },
      { ...AWAY, id: 8n, name: "Away" },
    ],
    join: [{ ...JOINABLE, id: 9n, name: "Open" }],
  };
  const named = (name: string, label: string) =>
    within(screen.getByRole("article", { name })).getByRole<HTMLButtonElement>(
      "button",
      { name: label },
    );

  function lobbyButtons() {
    return allButtons().filter((button) =>
      [JOIN, REJOIN, DELETE].includes(button.textContent),
    );
  }

  it.each([
    ["Open", JOIN, "joining"],
    ["Away", REJOIN, "rejoining"],
  ] as const)(
    "from the press of %s: the button pressed reads its working words and every Join, Rejoin and Delete is disabled",
    async (name, label, working) => {
      const s = setup();
      await s.show(MIXED);
      fireEvent.click(named(name, label));
      await s.settled();

      const busy = within(
        screen.getByRole("article", { name }),
      ).getByRole<HTMLButtonElement>("button", {
        name: t(`lobby.actions.${working}`),
      });
      expect(busy.disabled).toBe(true);
      // The two others of the three kinds keep their words, and are disabled.
      expect(lobbyButtons()).toHaveLength(2);
      expect(lobbyButtons().every((button) => button.disabled)).toBe(true);
    },
  );

  it("disables every Join, Rejoin and Delete, and nothing else, while a Join waits", async () => {
    const s = setup();
    await s.show(MIXED);
    fireEvent.click(named("Open", JOIN));
    await s.settled();

    // Hosted's Delete, Away's Rejoin and the pressed Join all show disabled.
    expect(named("Hosted", DELETE).disabled).toBe(true);
    expect(named("Away", REJOIN).disabled).toBe(true);
    expect(
      within(
        screen.getByRole("article", { name: "Open" }),
      ).getByRole<HTMLButtonElement>("button", {
        name: t("lobby.actions.joining"),
      }).disabled,
    ).toBe(true);

    // Not the links, the search box or Create game.
    const links = screen.getAllByRole("link", {
      name: t("lobby.actions.watch"),
    });
    expect(links.length).toBeGreaterThan(0);
    expect(screen.getByRole<HTMLInputElement>("searchbox").disabled).toBe(
      false,
    );
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: t("lobby.create") })
        .disabled,
    ).toBe(false);
    expect(
      within(screen.getByRole("article", { name: "Hosted" })).getByRole(
        "link",
        {
          name: t("lobby.actions.goToGame"),
        },
      ),
    ).toBeTruthy();
  });

  it("reads Deleting… and disables the other three-kind buttons while a deletion waits for its snapshot", async () => {
    const s = setup();
    await s.show(MIXED);
    fireEvent.click(named("Hosted", DELETE));
    await s.settled();
    fireEvent.click(confirmDelete());
    await s.settled();

    expect(
      within(
        screen.getByRole("article", { name: "Hosted" }),
      ).getByRole<HTMLButtonElement>("button", {
        name: t("lobby.actions.deleting"),
      }).disabled,
    ).toBe(true);
    expect(named("Away", REJOIN).disabled).toBe(true);
    expect(named("Open", JOIN).disabled).toBe(true);
    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: t("lobby.create") })
        .disabled,
    ).toBe(false);
  });

  it("lasts until the call has answered: the buttons are disabled while the call is out, and the page then goes to the game", async () => {
    const s = setup();
    const call = deferred();
    s.answers.joinGame = () => call.promise;
    await s.show(MIXED);
    fireEvent.click(named("Open", JOIN));
    await s.settled();
    await s.send(
      snap(pregameGame({ seats: [KIM, null, null, null] }), { name: "Open" }),
    );
    await s.settled();
    expect(s.requests("JoinGame")).toHaveLength(1);
    expect(named("Hosted", DELETE).disabled).toBe(true);
    expect(s.pathname()).toBe("/");

    await act(async () => {
      call.resolve();
      await settle();
    });
    expect(s.pathname()).toBe("/games/9");
  });

  it("ends, with the buttons live, when it ended without a call", async () => {
    const s = setup();
    await s.show(MIXED);
    fireEvent.click(named("Open", JOIN));
    await s.settled();
    await s.send(
      snap(
        pregameGame({
          seats: [KIM, human(3, "Lee"), human(4, "Sam"), human(5, "Joe")],
          join: JoinOption.FULL,
        }),
        { name: "Open" },
      ),
    );
    await s.settled();
    expect(named("Hosted", DELETE).disabled).toBe(false);
    expect(named("Away", REJOIN).disabled).toBe(false);
    expect(named("Open", JOIN).disabled).toBe(false);
  });

  it("is one at a time: no second action is started while one is in hand", async () => {
    const s = setup();
    await s.show(MIXED);
    fireEvent.click(named("Open", JOIN));
    await s.settled();
    fireEvent.click(named("Away", REJOIN));
    fireEvent.click(named("Hosted", DELETE));
    await s.settled();
    expect(s.games.requests.map((r) => r.gameId)).toEqual([9n]);
    expect(noDialog()).toBe(true);
  });
});

describe("a game found missing or deleted", () => {
  const gone = {
    notFound: (s: Setup) => {
      s.games.fail(serverError(ErrorCode.GAME_NOT_FOUND));
    },
    deleted: (s: Setup) => {
      s.games.send({ message: { case: "deleted", value: {} } });
    },
  };

  async function lost(s: Setup, how: keyof typeof gone) {
    await vi.waitFor(() => {
      expect(s.games.open()).toBe(1);
    });
    await act(async () => {
      gone[how](s);
      await settle();
    });
    await s.advance(1_000);
  }

  it.each([
    ["Join", "join", JOINABLE, JOIN],
    ["Rejoin", "mine", AWAY, REJOIN],
  ] as const)(
    "while %s waits for its snapshot, raises the notice once by the card's name, calls nothing and stays",
    async (_what, list, e, label) => {
      for (const how of ["notFound", "deleted"] as const) {
        const s = await pressed(list, e, label);
        await lost(s, how);
        expect(notices("gameDeleted")).toHaveLength(1);
        expect(s.actions()).toEqual([]);
        expect(s.pathname()).toBe("/");
        expect(inCard(label).disabled).toBe(false);
        expect(screen.queryByRole("alert")).toBeNull();
        screen.getAllByRole("button").forEach(() => undefined);
        // A fresh page for the next way.
        document.body.innerHTML = "";
      }
    },
  );

  it.each(["notFound", "deleted"] as const)(
    "while the Delete dialog is open with no snapshot held (%s), closes it, calls nothing and raises the notice once",
    async (how) => {
      const s = setup();
      await s.show({ mine: [HOSTED] });
      press(DELETE);
      await s.settled();
      await lost(s, how);
      expect(noDialog()).toBe(true);
      expect(s.actions()).toEqual([]);
      expect(notices("gameDeleted")).toHaveLength(1);
      expect(s.pathname()).toBe("/");
    },
  );

  it("while the Delete dialog is open with a snapshot held, closes it, calls nothing and raises the notice once", async () => {
    const s = setup();
    await s.show({ mine: [HOSTED] });
    press(DELETE);
    await s.settled();
    await s.send(snap(pregameGame({ seats: [ME, KIM, null, null] })));
    await lost(s, "deleted");
    expect(noDialog()).toBe(true);
    expect(s.actions()).toEqual([]);
    expect(notices("gameDeleted")).toHaveLength(1);
  });

  it.each(["notFound", "deleted"] as const)(
    "while a confirmed Delete waits for its snapshot (%s), calls nothing and raises the notice once",
    async (how) => {
      const s = setup();
      await s.show({ mine: [HOSTED] });
      press(DELETE);
      await s.settled();
      fireEvent.click(confirmDelete());
      await s.settled();
      await lost(s, how);
      expect(s.actions()).toEqual([]);
      expect(notices("gameDeleted")).toHaveLength(1);
      expect(inCard(DELETE).disabled).toBe(false);
    },
  );
});

describe("leaving the lobby while an action waits for its snapshot", () => {
  it("abandons the action: nothing is called, and the stream closes if the page does not use the game", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    await act(async () => {
      s.history.push("/no/such/page");
      await settle();
    });
    await s.advance(0);
    expect(s.games.open()).toBe(0);
    await s.advance(60_000);
    expect(s.actions()).toEqual([]);
  });

  it("makes no call for the action when the snapshot arrives after the page went to the same game, and keeps the stream", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    fireEvent.click(
      within(card()).getByRole("link", { name: t("lobby.actions.watch") }),
    );
    await s.advance(0);
    expect(s.pathname()).toBe("/games/7");

    await s.send(freeSeat());
    await s.settled();
    expect(s.actions()).toEqual([]);
    expect(s.games.requests).toHaveLength(1);
    expect(s.games.open()).toBe(1);
    expect(await screen.findByText(t("setup.kicker"))).toBeTruthy();
  });

  it("lets the stream close once the page that used the game is left too", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    fireEvent.click(
      within(card()).getByRole("link", { name: t("lobby.actions.watch") }),
    );
    await s.advance(0);
    await s.send(freeSeat());
    await s.settled();
    expect(s.games.open()).toBe(1);

    await act(async () => {
      s.history.push("/no/such/page");
      await settle();
    });
    await s.advance(0);
    expect(s.games.open()).toBe(0);
  });

  it("abandons a Rejoin the same way", async () => {
    const s = await pressed("mine", AWAY, REJOIN);
    await act(async () => {
      s.history.push("/games/7");
      await settle();
    });
    await s.send(
      snap(biddingGame({ awayFrom: Seat.SEAT_2, canTakeSeatBack: true })),
    );
    await s.settled();
    expect(s.actions()).toEqual([]);
    expect(s.games.requests).toHaveLength(1);
  });

  it("abandons a confirmed Delete waiting for its snapshot", async () => {
    const s = setup();
    await s.show({ mine: [HOSTED] });
    press(DELETE);
    await s.settled();
    fireEvent.click(confirmDelete());
    await s.settled();
    fireEvent.click(
      within(card()).getByRole("link", { name: t("lobby.actions.goToGame") }),
    );
    await s.advance(0);
    await s.send(snap(pregameGame({ seats: [ME, KIM, null, null] })));
    await s.settled();
    expect(s.actions()).toEqual([]);
    expect(s.games.open()).toBe(1);
    expect(s.games.requests).toHaveLength(1);
  });

  it("closes the stream of a Delete dialog still open when the lobby is left", async () => {
    const s = setup();
    await s.show({ mine: [HOSTED] });
    press(DELETE);
    await s.settled();
    await act(async () => {
      s.history.push("/no/such/page");
      await settle();
    });
    await s.advance(0);
    expect(s.games.open()).toBe(0);
    expect(s.actions()).toEqual([]);
  });
});

describe("a stream that fails to connect", () => {
  it("is retried with the reconnecting indicator, and the action waits", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    await s.streamOpened();
    s.games.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.advance(INDICATOR_DELAY_MS);

    expect(screen.getByRole("status").textContent).toContain(
      t("connection.reconnecting"),
    );
    expect(s.actions()).toEqual([]);
    expect(inCard(t("lobby.actions.joining")).disabled).toBe(true);

    await s.advance(FIRST_RETRY_MS * 2);
    expect(s.games.requests.length).toBeGreaterThan(1);
    await s.send(freeSeat());
    await s.settled();
    expect(s.requests<JoinGameRequest>("JoinGame")).toHaveLength(1);
    expect(s.requests<JoinGameRequest>("JoinGame")[0]?.version).toBe(5n);
    expect(s.pathname()).toBe("/games/7");
  });

  it("raises no toast for the failure", async () => {
    const s = await pressed("join", JOINABLE, JOIN);
    await s.streamOpened();
    s.games.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.advance(INDICATOR_DELAY_MS * 2);
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("a card that leaves the lists while its Delete dialog is open", () => {
  it("cancels the deletion, so another card's Delete still opens its dialog", async () => {
    const s = setup();
    const other = { ...HOSTED, id: 9n, name: "Other" };
    await s.show({ mine: [HOSTED, other] });
    press(DELETE);
    await s.settled();
    expect(confirmDialog()).toBeTruthy();

    // The game finishes, say, and leaves "My games" without being deleted.
    await act(async () => {
      s.lobby.send({
        message: {
          case: "lists",
          value: { token: "u", myGames: [entry(other)] },
        },
      });
      await settle();
    });
    await s.settled();
    expect(noDialog()).toBe(true);
    await vi.waitFor(() => {
      expect(s.games.open()).toBe(0);
    });

    fireEvent.click(
      within(screen.getByRole("article", { name: "Other" })).getByRole(
        "button",
        { name: DELETE },
      ),
    );
    await s.settled();
    expect(confirmDialog()).toBeTruthy();
    expect(s.actions()).toEqual([]);
  });
});
