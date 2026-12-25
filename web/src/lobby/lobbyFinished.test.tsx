// @vitest-environment jsdom
import { type MessageInitShape } from "@bufbuild/protobuf";
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type { Occupant } from "../gen/nommie/v1/game_pb";
import type {
  FinishedGame,
  ListFinishedGamesRequest,
  LobbyGameSchema,
} from "../gen/nommie/v1/lobby_pb";
import { INDICATOR_DELAY_MS } from "../live/timings";
import {
  driveStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { finishedGameEntry } from "../test/finishedGames";
import { ai, human } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** The signed-in person is Ada, user 1. */
const ME = human(1, "Ada");

function game(
  id: number,
  name: string,
  seats: readonly (Occupant | undefined)[] = [
    ME,
    human(2, "Kim"),
    human(3, "Lee"),
    human(4, "Sam"),
  ],
): FinishedGame {
  return finishedGameEntry({ gameId: BigInt(id), name, seats });
}

interface Page {
  readonly games: FinishedGame[];
  readonly nextPageToken?: string;
}
type Handler = (request: ListFinishedGamesRequest) => Page | Promise<Page>;

/** Holds a handler's answer until a test lets it go. */
function gate() {
  let release: () => void = () => undefined;
  const released = new Promise<void>((resolve) => {
    release = resolve;
  });
  return {
    released,
    release: () => {
      release();
    },
  };
}

interface Live {
  readonly id: bigint;
  readonly name: string;
  readonly started?: boolean;
  readonly seats?: Occupant[];
}
const live = (e: Live): MessageInitShape<typeof LobbyGameSchema> => ({
  gameId: e.id,
  name: e.name,
  started: e.started ?? false,
  seats: e.seats ?? [],
});

interface Lists {
  readonly mine?: readonly Live[];
  readonly join?: readonly Live[];
  readonly watch?: readonly Live[];
  readonly token?: string;
  /** The server's totals, over every game; zero unless given. */
  readonly gamesToJoinTotal?: number;
  readonly gamesToWatchTotal?: number;
  readonly freeSeatsTotal?: number;
}

function setup(handler: Handler) {
  const lobby: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    lobby: {
      watchLobby: lobby.handler,
      listFinishedGames: (request) => Promise.resolve(handler(request)),
    },
  });
  const app = renderApp({ server });
  return {
    ...app,
    server,
    lobby,
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [], token: "w" },
          },
        });
        await settle();
      });
    },
    /** Sends the lobby's lists on its open stream. */
    async show(lists: Lists = {}) {
      await vi.waitFor(() => {
        expect(lobby.open()).toBe(1);
      });
      await act(async () => {
        lobby.send({
          message: {
            case: "lists",
            value: {
              token: lists.token ?? "t",
              myGames: (lists.mine ?? []).map(live),
              gamesToJoin: (lists.join ?? []).map(live),
              gamesToWatch: (lists.watch ?? []).map(live),
              gamesToJoinTotal: lists.gamesToJoinTotal,
              gamesToWatchTotal: lists.gamesToWatchTotal,
              freeSeatsTotal: lists.freeSeatsTotal,
            },
          },
        });
        await settle();
      });
    },
    async advance(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    async flush() {
      await act(async () => {
        await settle();
      });
    },
    requests: () =>
      server.received
        .filter((call) => call.procedure.endsWith("/ListFinishedGames"))
        .map((call) => call.message as ListFinishedGamesRequest),
  };
}

/** Opens the lobby, with the three live lists sent as given. */
async function open(handler: Handler, lists: Lists = {}) {
  const s = setup(handler);
  await s.load();
  await s.show(lists);
  return s;
}

const finishedPanel = () =>
  screen.getByRole("region", { name: t("lobby.lists.finished.title") });
const livePanel = (list: "mine" | "toJoin" | "toWatch") =>
  screen.getByRole("region", { name: t(`lobby.lists.${list}.title`) });
const namesIn = (region: HTMLElement) =>
  within(region)
    .queryAllByRole("heading", { level: 3 })
    .map((each) => each.textContent);
const allLink = () =>
  screen.queryByRole("link", { name: t("lobby.lists.finished.all") });
const search = () => screen.queryByRole<HTMLInputElement>("searchbox");
const type = (query: string) => {
  const box = search();
  if (!box) throw new Error("no search box");
  fireEvent.change(box, { target: { value: query } });
};

const THREE: Page = {
  games: [game(3, "Charlie"), game(1, "Alpha"), game(2, "Bravo")],
};

describe("the panel", () => {
  it("is a section named Recently finished, after Games to join and Games to watch", async () => {
    await open(() => THREE, {
      join: [{ id: 9n, name: "Joinable" }],
      watch: [{ id: 8n, name: "Watchable" }],
    });
    await screen.findByRole("article", { name: "Alpha" });
    const after = (a: Node, b: Node) =>
      Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    expect(after(livePanel("toJoin"), finishedPanel())).toBe(true);
    expect(after(livePanel("toWatch"), finishedPanel())).toBe(true);
  });

  it("asks for five games from the start when the lobby opens", async () => {
    const s = await open(() => THREE);
    await s.flush();
    expect(s.requests().length).toBeGreaterThan(0);
    for (const request of s.requests()) {
      expect(request.pageSize).toBe(5);
      expect(request.pageToken).toBe("");
    }
  });

  it("shows the loading line until answered, while the other panels show their games", async () => {
    const answer = gate();
    const s = await open(
      async () => {
        await answer.released;
        return THREE;
      },
      {
        mine: [{ id: 5n, name: "Mine", seats: [ME] }],
        join: [{ id: 6n, name: "Joinable" }],
        watch: [{ id: 7n, name: "Watchable", started: true }],
      },
    );
    await s.flush();
    expect(within(finishedPanel()).getByText(t("loading"))).toBeTruthy();
    expect(within(finishedPanel()).queryByRole("article")).toBeNull();
    expect(
      within(livePanel("mine")).getByRole("article", { name: "Mine" }),
    ).toBeTruthy();
    expect(
      within(livePanel("toJoin")).getByRole("article", { name: "Joinable" }),
    ).toBeTruthy();
    expect(
      within(livePanel("toWatch")).getByRole("article", { name: "Watchable" }),
    ).toBeTruthy();

    answer.release();
    await s.flush();
    expect(within(finishedPanel()).queryByText(t("loading"))).toBeNull();
    expect(
      within(finishedPanel()).getByRole("article", { name: "Alpha" }),
    ).toBeTruthy();
  });

  it("says No finished games yet, with no link to the history, when answered with none", async () => {
    await open(() => ({ games: [] }));
    expect(
      await within(finishedPanel()).findByText(t("lobby.lists.finished.empty")),
    ).toBeTruthy();
    expect(allLink()).toBeNull();
    expect(within(finishedPanel()).queryByRole("article")).toBeNull();
  });

  it.each([[""], ["more"]])(
    "shows a row for each game in the order sent and the link All finished games to the history, whether the token is %j or not",
    async (token) => {
      await open(() => ({ ...THREE, nextPageToken: token }));
      await within(finishedPanel()).findByRole("article", { name: "Alpha" });
      expect(namesIn(finishedPanel())).toEqual(["Charlie", "Alpha", "Bravo"]);
      expect(allLink()?.getAttribute("href")).toBe("/history");
    },
  );

  it("shows the same row as the history page: a View game link to the game", async () => {
    await open(() => THREE);
    const row = await within(finishedPanel()).findByRole("article", {
      name: "Alpha",
    });
    expect(
      within(row)
        .getByRole("link", { name: t("history.row.view") })
        .getAttribute("href"),
    ).toBe("/games/1");
  });

  it("leaves the stat cards as they are with finished games", async () => {
    // One game to join with a free seat... three free seats, one started game of mine.
    await open(() => THREE, {
      mine: [{ id: 5n, name: "Mine", seats: [ME], started: true }],
      join: [{ id: 6n, name: "Joinable", seats: [human(2, "Kim")] }],
      gamesToJoinTotal: 1,
      freeSeatsTotal: 3,
    });
    await screen.findByRole("article", { name: "Alpha" });
    const figure = (stat: "joinable" | "seats" | "inProgress") => {
      const note = t(`lobby.stats.${stat}.description`);
      const label = screen
        .getAllByText(t(`lobby.stats.${stat}.label`))
        .find((each) => each.parentElement?.textContent.includes(note));
      const card = label?.parentElement;
      if (!label || !card) throw new Error("no stat card");
      return card.textContent
        .slice(label.textContent.length)
        .slice(0, -note.length);
    };
    expect(figure("joinable")).toBe("1");
    expect(figure("seats")).toBe("3");
    expect(figure("inProgress")).toBe("1");
  });

  describe("is not refreshed", () => {
    it("by the clock, a new message on the lobby's stream or typing in the search box", async () => {
      const s = await open(() => THREE, {
        join: [{ id: 6n, name: "Joinable" }],
      });
      await within(finishedPanel()).findByRole("article", { name: "Alpha" });
      const sent = s.requests().length;

      await s.show({ join: [{ id: 7n, name: "Another" }], token: "t2" });
      expect(s.requests()).toHaveLength(sent);

      type("alp");
      type("");
      expect(s.requests()).toHaveLength(sent);

      await s.advance(10 * 60_000);
      expect(s.requests()).toHaveLength(sent);
    });
  });

  describe("on returning to the lobby", () => {
    it("asks again, and shows the loading line, not the earlier games, until answered", async () => {
      const second = gate();
      let answered = 0;
      const s = await open(async () => {
        answered++;
        if (answered > 2) await second.released;
        return THREE;
      });
      await within(finishedPanel()).findByRole("article", { name: "Alpha" });
      const sent = s.requests().length;

      act(() => {
        s.history.push("/settings");
      });
      await s.flush();
      fireEvent.click(
        within(screen.getByRole("banner")).getByRole("link", {
          name: t("header.brand.lobby"),
        }),
      );
      await s.flush();

      expect(s.requests().length).toBeGreaterThan(sent);
      const latest = s.requests().at(-1);
      expect(latest?.pageSize).toBe(5);
      expect(latest?.pageToken).toBe("");
      expect(within(finishedPanel()).getByText(t("loading"))).toBeTruthy();
      expect(screen.queryByRole("article", { name: "Alpha" })).toBeNull();

      second.release();
      await s.flush();
      expect(
        within(finishedPanel()).getByRole("article", { name: "Alpha" }),
      ).toBeTruthy();
    });
  });
});

describe("the search", () => {
  const GAMES: Page = {
    games: [
      game(101, "Friday Night", [ME, human(2, "Kim Park"), ai(), ai()]),
      game(202, "Chess Club", [
        human(3, "Lee Moss"),
        ai("Joe Rowe"),
        ai(),
        ai(),
      ]),
      game(4207, "Late One", [human(4, "Sam"), human(5, "Zed"), ai(), ai()]),
    ],
  };

  it("shows when the finished games are the only games", async () => {
    await open(() => GAMES);
    await screen.findByRole("article", { name: "Chess Club" });
    expect(search()).not.toBeNull();
  });

  it("does not show until the lobby's first lists arrive, though the finished games are answered, and shows once they arrive empty", async () => {
    const s = setup(() => GAMES);
    await s.load();
    await screen.findByRole("article", { name: "Chess Club" });
    await s.flush();
    expect(search()).toBeNull();

    await s.show({});
    expect(search()).not.toBeNull();
  });

  it("does not show when there are no games at all", async () => {
    await open(() => ({ games: [] }));
    await screen.findByText(t("lobby.lists.finished.empty"));
    expect(search()).toBeNull();
  });

  it.each([
    ["a game's name", "chess", ["Chess Club"]],
    ["part of a name, in other case", "NIGHT", ["Friday Night"]],
    ["a game's id", "4207", ["Late One"]],
    ["part of an id", "20", ["Chess Club", "Late One"]],
    ["the name of a person at the table", "kim park", ["Friday Night"]],
    [
      "the name of the person an AI player plays for",
      "joe rowe",
      ["Chess Club"],
    ],
    ["a query with blanks round it", "  zed ", ["Late One"]],
    ["a blank query", "   ", ["Friday Night", "Chess Club", "Late One"]],
  ])("filters the panel by %s", async (_what, query, expected) => {
    await open(() => GAMES);
    await screen.findByRole("article", { name: "Chess Club" });
    type(query);
    expect(namesIn(finishedPanel())).toEqual(expected);
  });

  it.each([
    ["first", "Quentin", 0],
    ["second", "Rosalind", 1],
    ["third", "Soren", 2],
    ["fourth, the person an AI player plays for", "Tamsin", 3],
  ])("matches a person in the %s seat", async (_which, person, seat) => {
    // Each game holds one of the four people, in the seat of its number.
    const people = ["Quentin", "Rosalind", "Soren", "Tamsin"];
    const names = ["Seat one", "Seat two", "Seat three", "Seat four"];
    const seats = (at: number) => {
      const occupants = [
        human(10, "Una"),
        human(11, "Vik"),
        human(12, "Wen"),
        human(13, "Xan"),
      ];
      const who = people[at] ?? "";
      occupants[at] = at === 3 ? ai(who) : human(20 + at, who);
      return occupants;
    };
    await open(() => ({
      games: names.map((name, at) => game(at + 1, name, seats(at))),
    }));
    await screen.findByRole("article", { name: "Seat one" });
    type(person.toLowerCase());
    expect(namesIn(finishedPanel())).toEqual([names[seat]]);
  });

  it("does not match the name drawn for an AI player's seat", async () => {
    await open(() => ({
      games: [
        game(1, "Plain", [
          human(2, "Kim"),
          ai(undefined, { displayName: "Marvin" }),
          human(3, "Lee"),
          human(4, "Sam"),
        ]),
      ],
    }));
    await screen.findByRole("article", { name: "Plain" });
    type("marvin");
    expect(within(finishedPanel()).queryByRole("article")).toBeNull();
  });

  it("says No games match your search, and keeps the link, when games have no match", async () => {
    await open(() => GAMES);
    await screen.findByRole("article", { name: "Chess Club" });
    type("nothing is called this");
    expect(
      within(finishedPanel()).getByText(t("lobby.search.noMatches")),
    ).toBeTruthy();
    expect(within(finishedPanel()).queryByRole("article")).toBeNull();
    expect(allLink()?.getAttribute("href")).toBe("/history");
  });
});

describe("when the request fails", () => {
  const ARGS = { pageSize: 5, pageToken: "" };

  async function start(error: ConnectError, signedOut = false) {
    const state: { failure: ConnectError | null } = { failure: error };
    const s = setup(() => {
      if (state.failure) throw state.failure;
      return THREE;
    });
    if (!signedOut) {
      await s.load();
      await s.show();
    }
    await s.flush();
    return {
      ...s,
      mend() {
        state.failure = null;
      },
    };
  }

  it("is sent again, with the same arguments, whatever the error, until answered, and then shows the games", async () => {
    const s = await start(serverError(ErrorCode.INVALID_CURSOR));
    const first = s.requests().length;
    expect(first).toBeGreaterThan(0);
    await s.advance(5_000);
    expect(s.requests().length).toBeGreaterThan(first);
    for (const request of s.requests()) {
      expect(request.pageSize).toBe(ARGS.pageSize);
      expect(request.pageToken).toBe(ARGS.pageToken);
    }
    s.mend();
    await s.advance(10_000);
    expect(
      within(finishedPanel()).getByRole("article", { name: "Alpha" }),
    ).toBeTruthy();
  });

  it("keeps the loading line while retried, with no toast, no error and no Try again", async () => {
    const s = await start(serverError(ErrorCode.INTERNAL));
    await s.advance(5_000);
    expect(within(finishedPanel()).getByText(t("loading"))).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByRole("button", { name: /try again/i })).toBeNull();
  });

  it("shows the reconnecting indicator after the indicator's delay, and clears it when answered", async () => {
    const s = await start(serverError(ErrorCode.INTERNAL));
    expect(screen.queryByRole("status")).toBeNull();
    await s.advance(INDICATOR_DELAY_MS - 1);
    expect(screen.queryByRole("status")).toBeNull();
    await s.advance(1);
    expect(screen.getByRole("status").textContent).toContain(
      t("connection.reconnecting"),
    );
    s.mend();
    await s.advance(10_000);
    expect(
      within(finishedPanel()).getByRole("article", { name: "Alpha" }),
    ).toBeTruthy();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("waits at least its retry_after after RATE_LIMITED", async () => {
    const s = await start(
      serverError(ErrorCode.RATE_LIMITED, { retry_after: "20" }),
    );
    const sent = s.requests().length;
    expect(sent).toBeGreaterThan(0);
    await s.advance(19_999);
    expect(s.requests()).toHaveLength(sent);
    await s.advance(1);
    expect(s.requests().length).toBeGreaterThan(sent);
  });

  it("is not sent before retry_after after RATE_LIMITED, though a wake-up comes, and is sent when it has passed", async () => {
    const s = await start(
      serverError(ErrorCode.RATE_LIMITED, { retry_after: "20" }),
    );
    const sent = s.requests().length;
    await s.advance(5_000);
    act(() => {
      s.wake.fire();
    });
    await s.flush();
    expect(s.requests()).toHaveLength(sent);
    await s.advance(15_000);
    expect(s.requests().length).toBeGreaterThan(sent);
  });

  it("is sent at once when the wake-up comes", async () => {
    const s = await start(serverError(ErrorCode.INTERNAL));
    const sent = s.requests().length;
    act(() => {
      s.wake.fire();
    });
    await s.flush();
    expect(s.requests().length).toBeGreaterThan(sent);
  });

  it("is stopped by leaving the lobby: nothing more is sent and the indicator clears", async () => {
    const s = await start(serverError(ErrorCode.INTERNAL));
    await s.advance(INDICATOR_DELAY_MS);
    expect(screen.getByRole("status")).toBeTruthy();
    act(() => {
      s.history.push("/settings");
    });
    await s.flush();
    const sent = s.requests().length;
    await s.advance(20_000);
    expect(s.requests()).toHaveLength(sent);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("is not sent again after UNAUTHENTICATED, and the player sees sign-in", async () => {
    const s = await start(serverError(ErrorCode.UNAUTHENTICATED), true);
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
    const sent = s.requests().length;
    await s.advance(20_000);
    expect(s.requests()).toHaveLength(sent);
  });
});
