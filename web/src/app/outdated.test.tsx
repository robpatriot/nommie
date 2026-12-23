// @vitest-environment jsdom
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { COMPATIBILITY } from "../gen/compatibility";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { RETRY_CAP_MS } from "../live/timings";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import {
  aUser,
  createFakeServer,
  serverError,
  type FakeHandlers,
  type FakeServer,
} from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const tooOld = () => serverError(ErrorCode.CLIENT_TOO_OLD);

/** A signed-in server whose lobby works; `overrides` replace its handlers. */
function lobbyServer(overrides: FakeHandlers = {}) {
  return createFakeServer({
    user: { getMe: () => ({ user: aUser() }), ...overrides.user },
    lobby: {
      watchLobby: emptyLobby,
      listFinishedGames: noFinishedGames,
      ...overrides.lobby,
    },
    ...(overrides.game && { game: overrides.game }),
  });
}

function count(server: FakeServer, procedure: string): number {
  return server.received.filter((call) => call.procedure.endsWith(procedure))
    .length;
}

/** The reload screen, and nothing else of the app. */
async function expectOnlyReloadScreen() {
  expect(
    await screen.findByRole("heading", { name: t("outdated.title") }),
  ).toBeTruthy();
  expect(screen.getAllByRole("heading")).toHaveLength(1);
  expect(screen.getAllByRole("button")).toHaveLength(1);
  expect(screen.getByText(t("outdated.body"))).toBeTruthy();
  expect(document.body.querySelectorAll("p")).toHaveLength(1);
  expect(screen.queryByRole("banner")).toBeNull();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByRole("status")).toBeNull();
  expect(screen.queryByRole("link")).toBeNull();
  expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
  expect(screen.queryByText(t("loading"))).toBeNull();
  expect(screen.queryByText(t("startFailed.title"))).toBeNull();
  expect(
    screen.queryByRole("button", {
      name: t("header.account.menu", { name: "Ada" }),
    }),
  ).toBeNull();
  expect(screen.queryByText(t("lobby.hero.title"))).toBeNull();
}

async function openCreateDialog() {
  fireEvent.click(
    await screen.findByRole("button", { name: t("lobby.create") }),
  );
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(
    within(dialog).getByRole("button", {
      name: t("lobby.createDialog.create"),
    }),
  );
}

describe("the compatibility header", () => {
  it("is on every call and stream the app makes", async () => {
    const userStreams: UserStreams = driveStreams();
    const server = lobbyServer({
      user: { watchUser: userStreams.handler },
      game: {
        createGame: () => {
          throw serverError(ErrorCode.INTERNAL);
        },
      },
    });
    const { clock } = renderApp({ server });
    await screen.findByRole("heading", { name: t("lobby.hero.title") });
    await act(() => clock.advance(0));
    await openCreateDialog();
    await act(() => clock.advance(0));

    for (const procedure of [
      "/GetMe",
      "/WatchUser",
      "/WatchLobby",
      "/ListFinishedGames",
      "/CreateGame",
    ]) {
      expect(count(server, procedure), procedure).toBeGreaterThan(0);
    }
    for (const call of server.received) {
      expect(call.compatibility, call.procedure).toBe(String(COMPATIBILITY));
    }
  });

  it("is on the signed-out start-up call", async () => {
    const server = createFakeServer({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      },
    });
    renderApp({ server });
    await screen.findByText(t("signIn.prompt"));
    expect(server.received.length).toBeGreaterThan(0);
    for (const call of server.received) {
      expect(call.compatibility).toBe(String(COMPATIBILITY));
    }
  });
});

describe("a page that is too old", () => {
  it("shows only the reload screen when the first call, GetMe, is refused", async () => {
    const { reload } = renderApp({
      server: createFakeServer({
        user: {
          getMe: () => {
            throw tooOld();
          },
        },
      }),
    });
    await expectOnlyReloadScreen();
    expect(reload).not.toHaveBeenCalled();
  });

  it("shows only the reload screen when an action made from a page is refused", async () => {
    const server = lobbyServer({
      game: {
        createGame: () => {
          throw tooOld();
        },
      },
    });
    const { clock, reload } = renderApp({ server });
    await screen.findByRole("heading", { name: t("lobby.hero.title") });
    await openCreateDialog();
    await act(() => clock.advance(0));
    await expectOnlyReloadScreen();
    expect(reload).not.toHaveBeenCalled();
  });

  it.each([
    ["the user stream", "user"],
    ["the lobby stream", "lobby"],
  ] as const)(
    "shows only the reload screen when %s is refused as it opens",
    async (_name, which) => {
      const refuse = () => {
        throw tooOld();
      };
      const server =
        which === "user"
          ? lobbyServer({ user: { watchUser: refuse } })
          : lobbyServer({ lobby: { watchLobby: refuse } });
      const { reload } = renderApp({ server });
      await expectOnlyReloadScreen();
      expect(reload).not.toHaveBeenCalled();
    },
  );

  it("shows only the reload screen when a paged list is refused", async () => {
    const server = lobbyServer({
      lobby: {
        listFinishedGames: () => {
          throw tooOld();
        },
      },
    });
    renderApp({ server });
    await expectOnlyReloadScreen();
  });
});

describe("a failed setting's alert", () => {
  /** Changes a setting on the settings page, the server refusing it as `error` says. */
  async function settingRefusedWith(error: () => ConnectError) {
    const server = lobbyServer({
      user: {
        setSetting: () => {
          throw error();
        },
      },
    });
    const rendered = renderApp({ server, path: "/settings" });
    fireEvent.click(
      await screen.findByRole("switch", {
        name: new RegExp(t("settings.confirmCardPlay.on.title")),
      }),
    );
    await act(() => rendered.clock.advance(0));
    expect(count(server, "/SetSetting")).toBe(1);
    return rendered;
  }

  it("shows under the setting for another failure, so that the next case can show its absence", async () => {
    await settingRefusedWith(() => serverError(ErrorCode.INTERNAL));
    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText(t("errors.INTERNAL"))).toBeTruthy();
    expect(
      screen
        .getByRole("region", { name: t("settings.confirmCardPlay.title") })
        .contains(alert),
    ).toBe(true);
  });

  it("is not shown for a refusal as too old: the reload screen alone", async () => {
    await settingRefusedWith(tooOld);
    await expectOnlyReloadScreen();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(
      screen.queryByRole("region", { name: t("toast.region") }),
    ).toBeNull();
    expect(screen.queryByText(t("errors.CLIENT_TOO_OLD"))).toBeNull();
    expect(screen.queryByText(t("errors.INTERNAL"))).toBeNull();
  });
});

describe("once the reload screen is shown", () => {
  /** Advances far past the back-off's cap, delivering a wake-up each time. */
  async function letTimePass(rendered: ReturnType<typeof renderApp>) {
    for (let i = 0; i < 3; i++) {
      await act(() => rendered.clock.advance(RETRY_CAP_MS * 2));
      rendered.wake.fire();
      await act(() => rendered.clock.advance(0));
    }
  }

  it("makes no call after a refused GetMe", async () => {
    const server = createFakeServer({
      user: {
        getMe: () => {
          throw tooOld();
        },
      },
    });
    const rendered = renderApp({ server });
    await expectOnlyReloadScreen();
    const before = server.received.length;
    await letTimePass(rendered);
    expect(server.received.length).toBe(before);
  });

  it("reopens no stream after a stream is refused", async () => {
    const streams: UserStreams = driveStreams();
    const server = lobbyServer({ user: { watchUser: streams.handler } });
    const rendered = renderApp({ server });
    await screen.findByRole("heading", { name: t("lobby.hero.title") });
    await act(() => rendered.clock.advance(0));
    streams.fail(tooOld());
    await expectOnlyReloadScreen();
    await act(() => rendered.clock.advance(0));
    const before = server.received.length;
    await letTimePass(rendered);
    expect(server.received.length).toBe(before);
  });

  it("reopens no lobby stream and retries no paged list", async () => {
    const server = lobbyServer({
      user: {
        watchUser: () => {
          throw tooOld();
        },
      },
      lobby: {
        watchLobby: () => {
          throw serverError(ErrorCode.SERVICE_UNAVAILABLE);
        },
        listFinishedGames: () => {
          throw serverError(ErrorCode.SERVICE_UNAVAILABLE);
        },
      },
    });
    const rendered = renderApp({ server });
    await expectOnlyReloadScreen();
    await act(() => rendered.clock.advance(0));
    const before = server.received.length;
    await letTimePass(rendered);
    expect(server.received.length).toBe(before);
  });

  it("makes no call after an action is refused", async () => {
    const userStreams: UserStreams = driveStreams();
    const server = lobbyServer({
      user: { watchUser: userStreams.handler },
      game: {
        createGame: () => {
          throw tooOld();
        },
      },
    });
    const rendered = renderApp({ server });
    await screen.findByRole("heading", { name: t("lobby.hero.title") });
    await openCreateDialog();
    await expectOnlyReloadScreen();
    await act(() => rendered.clock.advance(0));
    const before = server.received.length;
    await letTimePass(rendered);
    expect(server.received.length).toBe(before);
  });
});

describe("the reload screen stays", () => {
  async function inFlightThenRefused() {
    const userStreams: UserStreams = driveStreams();
    let settleCreate: { ok: () => void; fail: (e: ConnectError) => void } = {
      ok: () => undefined,
      fail: () => undefined,
    };
    const server = lobbyServer({
      user: { watchUser: userStreams.handler },
      game: {
        createGame: () =>
          new Promise((resolve, reject) => {
            settleCreate = {
              ok: () => {
                resolve({});
              },
              fail: reject,
            };
          }),
      },
    });
    const rendered = renderApp({ server });
    await screen.findByRole("heading", { name: t("lobby.hero.title") });
    await act(() => rendered.clock.advance(0));
    await openCreateDialog();
    await act(() => rendered.clock.advance(0));
    expect(count(server, "/CreateGame")).toBe(1);
    userStreams.fail(tooOld());
    await expectOnlyReloadScreen();
    return { ...rendered, server, settleCreate: () => settleCreate };
  }

  it("when an in-flight call then fails as unauthenticated", async () => {
    const s = await inFlightThenRefused();
    await act(async () => {
      s.settleCreate().fail(serverError(ErrorCode.UNAUTHENTICATED));
      await s.clock.advance(0);
    });
    await expectOnlyReloadScreen();
  });

  it("when an in-flight call then succeeds", async () => {
    const s = await inFlightThenRefused();
    await act(async () => {
      s.settleCreate().ok();
      await s.clock.advance(0);
    });
    await expectOnlyReloadScreen();
  });

  it("when an in-flight call then fails another way", async () => {
    const s = await inFlightThenRefused();
    await act(async () => {
      s.settleCreate().fail(serverError(ErrorCode.INTERNAL));
      await s.clock.advance(0);
    });
    await expectOnlyReloadScreen();
  });
});

describe("the reload button", () => {
  it("calls the reload function once when pressed, and never otherwise", async () => {
    const { reload, clock, wake } = renderApp({
      server: createFakeServer({
        user: {
          getMe: () => {
            throw tooOld();
          },
        },
      }),
    });
    await expectOnlyReloadScreen();
    await act(() => clock.advance(RETRY_CAP_MS * 2));
    wake.fire();
    expect(reload).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: t("outdated.reload") }));
    expect(reload).toHaveBeenCalledTimes(1);
  });
});
