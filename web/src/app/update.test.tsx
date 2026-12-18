// @vitest-environment jsdom
import type { MessageInitShape } from "@bufbuild/protobuf";
import type { HandlerContext } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type { WatchUserResponseSchema } from "../gen/nommie/v1/user_pb";
import { INDICATOR_DELAY_MS, RETRY_CAP_MS } from "../live/timings";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
} from "../test/drivenStreams";
import {
  aUser,
  createFakeServer,
  serverError,
  type FakeHandlers,
  type FakeServer,
} from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t, TEST_BUILD } from "../test/renderApp";

const OTHER = "fedcba987654";
const THIRD = "aaaaaaaaaaaa";

/** A user stream that sends its list at once and stays open. */
async function* openUserStream(
  _request: unknown,
  context: HandlerContext,
): AsyncIterable<MessageInitShape<typeof WatchUserResponseSchema>> {
  yield {
    message: { case: "waitingGames", value: { gameIds: [], token: "t" } },
  };
  await new Promise<void>((resolve) => {
    context.signal.addEventListener("abort", () => {
      resolve();
    });
  });
}

/** A signed-in server whose lobby and user streams work. */
function lobbyServer(overrides: FakeHandlers = {}) {
  return createFakeServer({
    user: {
      getMe: () => ({ user: aUser() }),
      watchUser: openUserStream,
      ...overrides.user,
    },
    lobby: {
      watchLobby: emptyLobby,
      listFinishedGames: noFinishedGames,
      ...overrides.lobby,
    },
    ...(overrides.game && { game: overrides.game }),
  });
}

function signedOutServer() {
  return createFakeServer({
    user: {
      getMe: () => {
        throw serverError(ErrorCode.UNAUTHENTICATED);
      },
    },
  });
}

type Rendered = ReturnType<typeof renderApp>;

/** Waits until the lobby is on screen and its streams have opened. */
async function atTheLobby(rendered: Rendered) {
  await screen.findByRole("heading", { name: t("lobby.hero.title") });
  await act(() => rendered.clock.advance(0));
}

/** A wake-up, and the work it starts. */
async function wakeUp(rendered: Rendered) {
  await act(async () => {
    rendered.wake.fire();
    await rendered.clock.advance(0);
  });
}

/** Lets the retries after dropped streams run. */
async function letRetriesRun(rendered: Rendered) {
  await act(() => rendered.clock.advance(RETRY_CAP_MS));
  await act(() => rendered.clock.advance(0));
}

function promptElement(): HTMLElement | null {
  const text = screen.queryByText(t("update.message"));
  return text?.closest<HTMLElement>('[role="status"]') ?? null;
}

function reads(rendered: Rendered): number {
  return rendered.publishedBuild.mock.calls.length;
}

/** A read that answers when the test says. */
function heldReads() {
  const waiting: ((id: string | null) => void)[] = [];
  return {
    read: () =>
      new Promise<string | null>((resolve) => {
        waiting.push(resolve);
      }),
    answer: (id: string | null) => {
      for (const resolve of waiting.splice(0)) resolve(id);
    },
  };
}

function expectNoQuietFailure() {
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByText(t("connection.reconnecting"))).toBeNull();
}

describe("the build check: when it reads", () => {
  it("makes no read on starting, signing in and opening the lobby (1)", async () => {
    const rendered = renderApp({ server: lobbyServer() });
    await atTheLobby(rendered);
    await act(() => rendered.clock.advance(INDICATOR_DELAY_MS * 2));
    expect(reads(rendered)).toBe(0);
    expect(promptElement()).toBeNull();
  });

  it("makes exactly one read for a wake-up, and no prompt when the ids are equal (2)", async () => {
    const rendered = renderApp({ server: lobbyServer() });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(1);
    expect(promptElement()).toBeNull();
    expect(rendered.reload).not.toHaveBeenCalled();
  });

  it("makes no read when signed in, then one for each wake-up once answered (2, 8)", async () => {
    const rendered = renderApp({ server: lobbyServer() });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    await wakeUp(rendered);
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(3);
  });

  it("reads while signed out and shows the prompt over the sign-in page (13)", async () => {
    const rendered = renderApp({
      server: signedOutServer(),
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await screen.findByText(t("signIn.prompt"));
    expect(reads(rendered)).toBe(0);
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(1);
    expect(promptElement()).not.toBeNull();
    expect(screen.getByText(t("signIn.prompt"))).toBeTruthy();
  });
});

describe("the prompt", () => {
  it("shows for a published id that differs from the own id (3)", async () => {
    const rendered = renderApp({
      server: lobbyServer(),
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    expect(promptElement()).toBeNull();
    await wakeUp(rendered);
    const prompt = promptElement();
    expect(prompt).not.toBeNull();
    expect(prompt?.getAttribute("role")).toBe("status");
    const inside = within(prompt as HTMLElement);
    expect(inside.getByText(t("update.message"))).toBeTruthy();
    expect(
      inside.getByRole("button", { name: t("update.reload") }),
    ).toBeTruthy();
    expect(
      inside.getByRole("button", { name: t("update.later") }),
    ).toBeTruthy();
    expect(rendered.reload).not.toHaveBeenCalled();
  });

  it("calls reload once when its reload button is pressed (4)", async () => {
    const rendered = renderApp({
      server: lobbyServer(),
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    expect(rendered.reload).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: t("update.reload") }));
    expect(rendered.reload).toHaveBeenCalledTimes(1);
  });

  it("goes when later is pressed, stays away for the same id, and returns for another (5)", async () => {
    const rendered = renderApp({
      server: lobbyServer(),
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    expect(promptElement()).not.toBeNull();

    fireEvent.click(screen.getByRole("button", { name: t("update.later") }));
    expect(promptElement()).toBeNull();

    await wakeUp(rendered);
    expect(reads(rendered)).toBe(2);
    expect(promptElement()).toBeNull();

    rendered.publishedBuild.mockResolvedValue(THIRD);
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(3);
    expect(promptElement()).not.toBeNull();
    expect(rendered.reload).not.toHaveBeenCalled();
  });

  it("is removed by a wake-up whose read answers the own id (6)", async () => {
    const rendered = renderApp({
      server: lobbyServer(),
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    expect(promptElement()).not.toBeNull();

    rendered.publishedBuild.mockResolvedValue(TEST_BUILD);
    await wakeUp(rendered);
    expect(promptElement()).toBeNull();
    expect(rendered.reload).not.toHaveBeenCalled();
  });
});

describe("a read that fails or finds no id (7)", () => {
  it.each([
    ["answers null", () => Promise.resolve(null)],
    ["rejects", () => Promise.reject(new TypeError("Failed to fetch"))],
  ] as const)(
    "when it %s, no prompt appears and nothing else shows",
    async (_name, failing) => {
      const rendered = renderApp({
        server: lobbyServer(),
        publishedBuild: failing,
      });
      await atTheLobby(rendered);
      await wakeUp(rendered);
      expect(reads(rendered)).toBe(1);
      await act(() => rendered.clock.advance(INDICATOR_DELAY_MS * 2));
      expect(promptElement()).toBeNull();
      expectNoQuietFailure();
    },
  );

  it.each([
    ["answers null", () => Promise.resolve(null)],
    ["rejects", () => Promise.reject(new TypeError("Failed to fetch"))],
  ] as const)(
    "when it %s, a prompt already showing stays",
    async (_name, failing) => {
      const rendered = renderApp({
        server: lobbyServer(),
        publishedBuild: () => Promise.resolve(OTHER),
      });
      await atTheLobby(rendered);
      await wakeUp(rendered);
      expect(promptElement()).not.toBeNull();

      rendered.publishedBuild.mockImplementation(failing);
      await wakeUp(rendered);
      expect(reads(rendered)).toBe(2);
      await act(() => rendered.clock.advance(INDICATOR_DELAY_MS * 2));
      expect(promptElement()).not.toBeNull();
      expectNoQuietFailure();
    },
  );

  it("when it fails after a dismissal, the dismissal still holds for the same id", async () => {
    const rendered = renderApp({
      server: lobbyServer(),
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    fireEvent.click(screen.getByRole("button", { name: t("update.later") }));

    rendered.publishedBuild.mockResolvedValue(null);
    await wakeUp(rendered);
    expect(promptElement()).toBeNull();
    rendered.publishedBuild.mockResolvedValue(OTHER);
    await wakeUp(rendered);
    expect(promptElement()).toBeNull();
  });
});

describe("a read still waiting for an answer (8)", () => {
  it("starts no second read for wake-ups or reconnects, and the next wake-up after the answer reads again", async () => {
    const held = heldReads();
    const server = lobbyServer();
    const rendered = renderApp({ server, publishedBuild: held.read });
    await atTheLobby(rendered);

    await wakeUp(rendered);
    expect(reads(rendered)).toBe(1);
    await wakeUp(rendered);
    await wakeUp(rendered);
    server.dropStreams();
    await letRetriesRun(rendered);
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(1);

    await act(async () => {
      held.answer(OTHER);
      await rendered.clock.advance(0);
    });
    expect(promptElement()).not.toBeNull();
    expect(reads(rendered)).toBe(1);

    await wakeUp(rendered);
    expect(reads(rendered)).toBe(2);
  });

  it("is freed also when the read rejects", async () => {
    let calls = 0;
    const rendered = renderApp({
      server: lobbyServer(),
      publishedBuild: () => {
        calls++;
        return calls === 1
          ? Promise.reject(new TypeError("Failed to fetch"))
          : Promise.resolve(OTHER);
      },
    });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(2);
    expect(promptElement()).not.toBeNull();
  });
});

describe("a stream that reconnects (9, 10)", () => {
  it("makes at least one read once the new streams have delivered", async () => {
    const server = lobbyServer();
    const rendered = renderApp({ server });
    await atTheLobby(rendered);
    expect(reads(rendered)).toBe(0);

    server.dropStreams();
    await letRetriesRun(rendered);
    expect(reads(rendered)).toBeGreaterThanOrEqual(1);
    expect(promptElement()).toBeNull();
  });

  it("shows the prompt when a reconnect finds a different page", async () => {
    const server = lobbyServer();
    const rendered = renderApp({
      server,
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    server.dropStreams();
    await letRetriesRun(rendered);
    expect(promptElement()).not.toBeNull();
    expect(rendered.reload).not.toHaveBeenCalled();
  });

  it("makes exactly one read when the read is held, though two streams reconnected", async () => {
    const server = lobbyServer();
    const rendered = renderApp({
      server,
      publishedBuild: () => new Promise<string | null>(() => undefined),
    });
    await atTheLobby(rendered);
    expect(reads(rendered)).toBe(0);

    server.dropStreams();
    await letRetriesRun(rendered);
    expect(reads(rendered)).toBe(1);
  });

  it("makes no read when a game stream opens for the first time", async () => {
    const games: GameStreams = driveStreams();
    const server = lobbyServer({ game: { watchGame: games.handler } });
    const rendered = renderApp({ server });
    await atTheLobby(rendered);

    await act(async () => {
      rendered.history.push("/games/7");
      await rendered.clock.advance(0);
    });
    await act(() => rendered.clock.advance(0));
    expect(games.requests).toHaveLength(1);
    await act(async () => {
      games.send({
        message: {
          case: "snapshot",
          value: { gameId: 7n, version: 1n, name: "Sam’s game" },
        },
      });
      await rendered.clock.advance(0);
    });
    expect(reads(rendered)).toBe(0);
    expect(promptElement()).toBeNull();
  });
});

describe("an app with no build id of its own (11)", () => {
  it("never reads and never shows the prompt", async () => {
    const server = lobbyServer();
    const rendered = renderApp({
      server,
      build: "",
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    await wakeUp(rendered);
    await wakeUp(rendered);
    server.dropStreams();
    await letRetriesRun(rendered);
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(0);
    expect(promptElement()).toBeNull();
    expect(rendered.reload).not.toHaveBeenCalled();
  });

  it("never reads while signed out either", async () => {
    const rendered = renderApp({
      server: signedOutServer(),
      build: "",
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await screen.findByText(t("signIn.prompt"));
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(0);
    expect(promptElement()).toBeNull();
  });
});

describe("an outdated session (12)", () => {
  it("makes no read on a wake-up, and shows the reload screen with no prompt", async () => {
    const rendered = renderApp({
      server: createFakeServer({
        user: {
          getMe: () => {
            throw serverError(ErrorCode.CLIENT_TOO_OLD);
          },
        },
      }),
      publishedBuild: () => Promise.resolve(OTHER),
    });
    expect(
      await screen.findByRole("heading", { name: t("outdated.title") }),
    ).toBeTruthy();
    await wakeUp(rendered);
    await act(() => rendered.clock.advance(RETRY_CAP_MS * 2));
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(0);
    expect(promptElement()).toBeNull();
    expect(
      screen.queryByRole("button", { name: t("update.later") }),
    ).toBeNull();
    expect(
      screen.getByRole("heading", { name: t("outdated.title") }),
    ).toBeTruthy();
    expect(rendered.reload).not.toHaveBeenCalled();
  });

  it("makes no read after a call is refused as too old later on", async () => {
    const server = lobbyServer({
      game: {
        createGame: () => {
          throw serverError(ErrorCode.CLIENT_TOO_OLD);
        },
      },
    });
    const rendered = renderApp({
      server,
      publishedBuild: () => Promise.resolve(OTHER),
    });
    await atTheLobby(rendered);
    fireEvent.click(
      await screen.findByRole("button", { name: t("lobby.create") }),
    );
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(
      within(dialog).getByRole("button", {
        name: t("lobby.createDialog.create"),
      }),
    );
    await act(() => rendered.clock.advance(0));
    expect(
      await screen.findByRole("heading", { name: t("outdated.title") }),
    ).toBeTruthy();
    await wakeUp(rendered);
    expect(reads(rendered)).toBe(0);
    expect(promptElement()).toBeNull();
  });
});

describe("the build header (14)", () => {
  function expectAllCarry(server: FakeServer, expected: string | null) {
    expect(server.received.length).toBeGreaterThan(0);
    for (const call of server.received) {
      expect(call.build, call.procedure).toBe(expected);
    }
  }

  it("is the own id on every call and stream", async () => {
    const server = lobbyServer({
      game: {
        createGame: () => {
          throw serverError(ErrorCode.INTERNAL);
        },
      },
    });
    const rendered = renderApp({ server });
    await atTheLobby(rendered);
    fireEvent.click(
      await screen.findByRole("button", { name: t("lobby.create") }),
    );
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(
      within(dialog).getByRole("button", {
        name: t("lobby.createDialog.create"),
      }),
    );
    await act(() => rendered.clock.advance(0));
    const procedures = server.received.map((call) => call.procedure);
    for (const name of [
      "/GetMe",
      "/WatchUser",
      "/WatchLobby",
      "/ListFinishedGames",
      "/CreateGame",
    ]) {
      expect(
        procedures.some((p) => p.endsWith(name)),
        name,
      ).toBe(true);
    }
    expectAllCarry(server, TEST_BUILD);
  });

  it("is the own id on a signed-out start-up call", async () => {
    const server = signedOutServer();
    renderApp({ server, build: "0a0b0c0d0e0f" });
    await screen.findByText(t("signIn.prompt"));
    expectAllCarry(server, "0a0b0c0d0e0f");
  });

  it("is not sent when the own id is empty", async () => {
    const server = lobbyServer();
    const rendered = renderApp({ server, build: "" });
    await atTheLobby(rendered);
    const procedures = server.received.map((call) => call.procedure);
    expect(procedures.some((p) => p.endsWith("/WatchLobby"))).toBe(true);
    expectAllCarry(server, null);
  });
});
