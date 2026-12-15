// @vitest-environment jsdom
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type {
  FinishedGame,
  ListFinishedGamesRequest,
} from "../gen/nommie/v1/lobby_pb";
import { INDICATOR_DELAY_MS } from "../live/timings";
import { driveStreams, type UserStreams } from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { finishedGameEntry } from "../test/finishedGames";
import { human } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** A finished game of the signed-in player (Ada, user 1) with the given name. */
function game(id: number, name: string): FinishedGame {
  return finishedGameEntry({
    gameId: BigInt(id),
    name,
    seats: [human(1, "Ada"), human(2, "Kim"), human(3, "Lee"), human(4, "Sam")],
  });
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

function setup(handler: Handler, path = "/history") {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    lobby: {
      listFinishedGames: (request) => {
        const page = handler(request);
        return Promise.resolve(page);
      },
    },
  });
  const app = renderApp({ server, path });
  return {
    ...app,
    server,
    /** Waits for the app to load, and gives the user stream its first list. */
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

const rowNames = () =>
  screen
    .queryAllByRole("heading", { level: 2 })
    .map((each) => each.textContent);
const showMore = () => screen.queryByRole("button", { name: "Show more" });
const loadingButton = () =>
  screen.queryByRole("button", { name: t("history.loadingMore") });
const viewLink = (name: string) =>
  within(screen.getByRole("article", { name })).getByRole("link", {
    name: t("history.row.view"),
  });

describe("the page", () => {
  it("shows the heading Game history with its line under it", async () => {
    const s = setup(() => ({ games: [] }));
    await s.load();
    const heading = await screen.findByRole("heading", {
      level: 1,
      name: t("history.title"),
    });
    const line = screen.getByText(t("history.description"));
    expect(
      heading.compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("puts Lobby / History in the header's trail, Lobby linking to the home address", async () => {
    const s = setup(() => ({ games: [] }));
    await s.load();
    const trail = screen.getByRole("navigation", {
      name: t("header.trail.label"),
    });
    expect(
      within(trail)
        .getByRole("link", { name: t("header.brand.lobby") })
        .getAttribute("href"),
    ).toBe("/");
    expect(within(trail).getByText(t("header.history"))).toBeTruthy();
  });

  it("asks for twenty games from the start when it opens, and shows the loading line until answered", async () => {
    const answer = gate();
    const s = setup(async () => {
      await answer.released;
      return { games: [game(1, "Alpha")] };
    });
    await s.load();
    await s.flush();
    expect(s.requests().length).toBeGreaterThan(0);
    for (const request of s.requests()) {
      expect(request.pageSize).toBe(20);
      expect(request.pageToken).toBe("");
    }
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(screen.queryByRole("article")).toBeNull();

    answer.release();
    await s.flush();
    expect(screen.queryByText(t("loading"))).toBeNull();
    expect(screen.getByRole("article", { name: "Alpha" })).toBeTruthy();
  });

  it("says no game was finished, with no Show more, when answered with none", async () => {
    const s = setup(() => ({ games: [] }));
    await s.load();
    expect(await screen.findByText(t("history.empty"))).toBeTruthy();
    expect(showMore()).toBeNull();
    expect(screen.queryByRole("article")).toBeNull();
  });

  it("shows a row for each game, in the order sent", async () => {
    const s = setup(() => ({
      games: [game(3, "Charlie"), game(1, "Alpha"), game(2, "Bravo")],
    }));
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    expect(rowNames()).toEqual(["Charlie", "Alpha", "Bravo"]);
  });

  it("has no Show more when the answer carries no token", async () => {
    const s = setup(() => ({ games: [game(1, "Alpha")], nextPageToken: "" }));
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    expect(showMore()).toBeNull();
  });

  it("has Show more when the answer carries a token", async () => {
    const s = setup(() => ({ games: [game(1, "Alpha")], nextPageToken: "p2" }));
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    expect(showMore()).toBeTruthy();
  });

  it("has no search box", async () => {
    const s = setup(() => ({ games: [game(1, "Alpha")], nextPageToken: "p2" }));
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    expect(screen.queryByRole("searchbox")).toBeNull();
  });
});

describe("Show more", () => {
  const FIRST = [game(1, "Alpha"), game(2, "Bravo")];

  it("sends one request with twenty and the latest token, and until it is answered disables the button, reading Loading…, keeps the rows and sends nothing on a second press", async () => {
    const answer = gate();
    const s = setup(async (request) => {
      if (request.pageToken === "") {
        return { games: FIRST, nextPageToken: "p2" };
      }
      await answer.released;
      return { games: [game(3, "Charlie")], nextPageToken: "" };
    });
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });

    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    await s.flush();

    const asked = s.requests().filter((request) => request.pageToken === "p2");
    expect(asked).toHaveLength(1);
    expect(asked[0]?.pageSize).toBe(20);
    const button = screen.getByRole<HTMLButtonElement>("button", {
      name: t("history.loadingMore"),
    });
    expect(button.disabled).toBe(true);
    expect(rowNames()).toEqual(["Alpha", "Bravo"]);

    fireEvent.click(button);
    await s.flush();
    expect(
      s.requests().filter((request) => request.pageToken === "p2"),
    ).toHaveLength(1);

    answer.release();
    await s.flush();
    expect(rowNames()).toEqual(["Alpha", "Bravo", "Charlie"]);
  });

  it("adds each page's games after those listed, in the order sent, and follows the token of the latest answer", async () => {
    const s = setup((request) => {
      switch (request.pageToken) {
        case "":
          return { games: FIRST, nextPageToken: "p2" };
        case "p2":
          return {
            games: [game(5, "Echo"), game(3, "Charlie")],
            nextPageToken: "p3",
          };
        default:
          return { games: [game(4, "Delta")], nextPageToken: "" };
      }
    });
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });

    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    await s.flush();
    expect(rowNames()).toEqual(["Alpha", "Bravo", "Echo", "Charlie"]);
    expect(showMore()).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    await s.flush();
    expect(rowNames()).toEqual(["Alpha", "Bravo", "Echo", "Charlie", "Delta"]);
    expect(showMore()).toBeNull();
    const last = s.requests().at(-1);
    expect(last?.pageToken).toBe("p3");
    expect(last?.pageSize).toBe(20);
  });

  it("moves the focus to the first game added when the button goes after an answer that added games", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { games: FIRST, nextPageToken: "p2" }
        : {
            games: [game(3, "Charlie"), game(4, "Delta")],
            nextPageToken: "",
          },
    );
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    const button = screen.getByRole("button", { name: "Show more" });
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(showMore()).toBeNull();
    expect(document.activeElement).toBe(viewLink("Charlie"));
  });

  it("moves the focus to the last game listed when the button goes after an answer with no games", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { games: FIRST, nextPageToken: "p2" }
        : { games: [], nextPageToken: "" },
    );
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    const button = screen.getByRole("button", { name: "Show more" });
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(showMore()).toBeNull();
    expect(rowNames()).toEqual(["Alpha", "Bravo"]);
    expect(document.activeElement).toBe(viewLink("Bravo"));
  });

  it.each([
    ["goes", ""],
    ["stays", "p3"],
  ])(
    "leaves the focus where the person moved it while the request was out, when the button %s",
    async (_what, next) => {
      const answer = gate();
      const s = setup(async (request) => {
        if (request.pageToken === "") {
          return { games: FIRST, nextPageToken: "p2" };
        }
        await answer.released;
        return { games: [game(3, "Charlie")], nextPageToken: next };
      });
      await s.load();
      await screen.findByRole("article", { name: "Alpha" });
      const button = screen.getByRole("button", { name: "Show more" });
      button.focus();
      fireEvent.click(button);
      await s.flush();

      const elsewhere = [
        within(
          screen.getByRole("navigation", { name: t("header.trail.label") }),
        ).getByRole("link", { name: t("header.brand.lobby") }),
        viewLink("Alpha"),
      ];
      for (const target of elsewhere) {
        target.focus();
        expect(document.activeElement).toBe(target);
      }
      // The last target focused is the other row's link.
      answer.release();
      await s.flush();
      expect(rowNames()).toEqual(["Alpha", "Bravo", "Charlie"]);
      expect(document.activeElement).toBe(viewLink("Alpha"));
    },
  );

  it("leaves the focus on the header's link when the answer arrives", async () => {
    const answer = gate();
    const s = setup(async (request) => {
      if (request.pageToken === "") {
        return { games: FIRST, nextPageToken: "p2" };
      }
      await answer.released;
      return { games: [game(3, "Charlie")], nextPageToken: "" };
    });
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    const button = screen.getByRole("button", { name: "Show more" });
    button.focus();
    fireEvent.click(button);
    await s.flush();
    const crumb = within(
      screen.getByRole("navigation", { name: t("header.trail.label") }),
    ).getByRole("link", { name: t("header.brand.lobby") });
    crumb.focus();
    answer.release();
    await s.flush();
    expect(showMore()).toBeNull();
    expect(document.activeElement).toBe(crumb);
  });

  it("keeps the focus on the button when it stays", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { games: FIRST, nextPageToken: "p2" }
        : { games: [game(3, "Charlie")], nextPageToken: "p3" },
    );
    await s.load();
    await screen.findByRole("article", { name: "Alpha" });
    const button = screen.getByRole("button", { name: "Show more" });
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(rowNames()).toEqual(["Alpha", "Bravo", "Charlie"]);
    const again = screen.getByRole("button", { name: "Show more" });
    expect(document.activeElement).toBe(again);
  });
});

/**
 * The three requests of the page's failures: the first page's, and a "Show
 * more". `which` says which one fails; the handler answers the others.
 */
describe.each(["the first page", "a Show more"] as const)(
  "when the request for %s fails",
  (which) => {
    const TOKEN = which === "the first page" ? "" : "p2";
    const SHOWN = which === "the first page" ? "Alpha" : "Charlie";

    function open() {
      // Held in an object: the handler reads it as the test changes it.
      const state: { failure: ConnectError | null } = { failure: null };
      const s = setup((request) => {
        if (request.pageToken === TOKEN && state.failure) throw state.failure;
        if (request.pageToken === "") {
          return {
            games: [game(1, "Alpha")],
            nextPageToken: which === "the first page" ? "" : "p2",
          };
        }
        return { games: [game(3, "Charlie")], nextPageToken: "" };
      });
      return {
        ...s,
        fail(error: ConnectError | null) {
          state.failure = error;
        },
        /** The requests that carry the token of the failing one. */
        attempts: () =>
          s.requests().filter((request) => request.pageToken === TOKEN),
        /** Gets to the failing request being made for the first time. */
        async start(error: ConnectError, signedOut = false) {
          if (which === "the first page") {
            state.failure = error;
            // The session ends before the user's stream is open.
            if (!signedOut) await s.load();
            await s.flush();
            return;
          }
          await s.load();
          await screen.findByRole("article", { name: "Alpha" });
          state.failure = error;
          fireEvent.click(screen.getByRole("button", { name: "Show more" }));
          await s.flush();
        },
      };
    }

    const loadingState = () => {
      if (which === "the first page") {
        expect(screen.getByText(t("loading"))).toBeTruthy();
      } else {
        expect(loadingButton()).toBeTruthy();
        expect(
          screen.getByRole<HTMLButtonElement>("button", {
            name: t("history.loadingMore"),
          }).disabled,
        ).toBe(true);
        expect(rowNames()).toEqual(["Alpha"]);
      }
    };

    it("sends it again with the same arguments, whatever the error, until it is answered, and then shows the games", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INVALID_CURSOR));
      const first = s.attempts().length;
      expect(first).toBeGreaterThan(0);

      await s.advance(5_000);
      expect(s.attempts().length).toBeGreaterThan(first);
      for (const request of s.attempts()) {
        expect(request.pageSize).toBe(20);
        expect(request.pageToken).toBe(TOKEN);
      }

      s.fail(null);
      await s.advance(10_000);
      expect(screen.getByRole("article", { name: SHOWN })).toBeTruthy();
      expect(screen.queryByText(t("loading"))).toBeNull();
      expect(loadingButton()).toBeNull();
    });

    it("keeps its loading state while it is retried, with no toast, no error and no Try again", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
      await s.advance(5_000);
      loadingState();
      expect(screen.queryByRole("alert")).toBeNull();
      expect(screen.queryByRole("button", { name: /try again/i })).toBeNull();
    });

    it("shows the reconnecting indicator once it has failed for the indicator's delay, and clears it when answered", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
      expect(screen.queryByRole("status")).toBeNull();
      await s.advance(INDICATOR_DELAY_MS - 1);
      expect(screen.queryByRole("status")).toBeNull();
      await s.advance(1);
      expect(screen.getByRole("status").textContent).toContain(
        t("connection.reconnecting"),
      );

      s.fail(null);
      await s.advance(10_000);
      expect(screen.getByRole("article", { name: SHOWN })).toBeTruthy();
      expect(screen.queryByRole("status")).toBeNull();
    });

    it("waits at least its retry_after after RATE_LIMITED", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.RATE_LIMITED, { retry_after: "20" }));
      const sent = s.attempts().length;
      expect(sent).toBeGreaterThan(0);
      await s.advance(19_999);
      expect(s.attempts()).toHaveLength(sent);
      await s.advance(1);
      expect(s.attempts().length).toBeGreaterThan(sent);
    });

    it("is not sent before retry_after after RATE_LIMITED, though a wake-up comes, and is sent when it has passed", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.RATE_LIMITED, { retry_after: "20" }));
      const sent = s.attempts().length;
      await s.advance(5_000);
      act(() => {
        s.wake.fire();
      });
      await s.flush();
      expect(s.attempts()).toHaveLength(sent);
      await s.advance(15_000);
      expect(s.attempts().length).toBeGreaterThan(sent);
    });

    it("is sent at once when the wake-up comes during the wait", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
      const sent = s.attempts().length;
      act(() => {
        s.wake.fire();
      });
      await s.flush();
      expect(s.attempts().length).toBeGreaterThan(sent);
    });

    it("is stopped by leaving the page: nothing more is sent and the indicator clears", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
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
      const s = open();
      await s.start(serverError(ErrorCode.UNAUTHENTICATED), true);
      expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
      const sent = s.requests().length;
      await s.advance(20_000);
      expect(s.requests()).toHaveLength(sent);
    });
  },
);
