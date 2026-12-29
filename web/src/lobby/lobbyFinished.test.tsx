// @vitest-environment jsdom
import { type MessageInitShape } from "@bufbuild/protobuf";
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
import { human } from "../test/gameSnapshots";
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
const namesIn = (region: HTMLElement) =>
  within(region)
    .queryAllByRole("heading", { level: 3 })
    .map((each) => each.textContent);
const allLink = () =>
  screen.queryByRole("link", { name: t("lobby.lists.finished.all") });
const THREE: Page = {
  games: [game(3, "Charlie"), game(1, "Alpha"), game(2, "Bravo")],
};

describe("the panel", () => {
  it("says No finished games yet, with no link to the history, when answered with none", async () => {
    await open(() => ({ games: [] }));
    expect(
      await within(finishedPanel()).findByText(t("lobby.lists.finished.empty")),
    ).toBeTruthy();
    expect(allLink()).toBeNull();
    expect(within(finishedPanel()).queryByRole("article")).toBeNull();
  });

  it("asks for five games, and shows a row for each in the order sent and the link to the history", async () => {
    const s = await open(() => THREE);
    await within(finishedPanel()).findByRole("article", { name: "Alpha" });
    expect(s.requests()[0]).toMatchObject({ pageSize: 5, pageToken: "" });
    expect(namesIn(finishedPanel())).toEqual(["Charlie", "Alpha", "Bravo"]);
    expect(allLink()?.getAttribute("href")).toBe("/history");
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

it("shows only the games that match the search, and says so when none does", async () => {
  await open(() => THREE);
  await screen.findByRole("article", { name: "Alpha" });
  const search = (query: string) => {
    fireEvent.change(screen.getByRole("searchbox"), {
      target: { value: query },
    });
  };
  search("alp");
  expect(namesIn(finishedPanel())).toEqual(["Alpha"]);

  search("nothing is called this");
  expect(
    within(finishedPanel()).getByText(t("lobby.search.noMatches")),
  ).toBeTruthy();
  expect(allLink()?.getAttribute("href")).toBe("/history");
});

it("asks again after a failure, with the reconnecting indicator, until answered", async () => {
  const server = { failing: true };
  const s = await open(() => {
    if (server.failing) throw serverError(ErrorCode.INTERNAL);
    return THREE;
  });
  await s.advance(INDICATOR_DELAY_MS);
  expect(screen.getByRole("status").textContent).toContain(
    t("connection.reconnecting"),
  );
  expect(within(finishedPanel()).getByText(t("loading"))).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();

  server.failing = false;
  await s.advance(10_000);
  expect(
    within(finishedPanel()).getByRole("article", { name: "Alpha" }),
  ).toBeTruthy();
  expect(screen.queryByRole("status")).toBeNull();
});
