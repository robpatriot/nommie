// @vitest-environment jsdom
import type { MessageInitShape } from "@bufbuild/protobuf";
import type { ConnectError, HandlerContext } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type {
  EnterGameRequest,
  EnterGameResponseSchema,
  WatchGameRequest,
} from "../gen/nommie/v1/game_service_pb";
import { INDICATOR_DELAY_MS } from "../live/timings";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const CODE = "K7M4";
const TRACE = "feedfacefeedfacefeedfacefeedface";

interface Entering {
  readonly request: EnterGameRequest;
  readonly succeed: () => void;
  readonly fail: (error: ConnectError) => void;
}

/**
 * Game 7 on the fake server. It is locked to the viewer until an EnterGame
 * call succeeds: `refusal` is what WatchGame answers meanwhile. Each EnterGame
 * call waits for the test to answer it.
 */
function setup(
  options: {
    path?: string;
    refusal?: ErrorCode | null;
    signedOut?: boolean;
  } = {},
) {
  const world = {
    refusal:
      options.refusal === undefined ? ErrorCode.GAME_LOCKED : options.refusal,
  };
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const entering: Entering[] = [];
  const server = createFakeServer({
    user: {
      getMe: () => {
        if (options.signedOut) throw serverError(ErrorCode.UNAUTHENTICATED);
        return { user: aUser() };
      },
      watchUser: users.handler,
    },
    game: {
      async *watchGame(request: WatchGameRequest, context: HandlerContext) {
        if (world.refusal !== null) throw serverError(world.refusal);
        yield* games.handler(request, context);
      },
      enterGame: (request) =>
        new Promise<MessageInitShape<typeof EnterGameResponseSchema>>(
          (resolve, reject) => {
            entering.push({
              request,
              succeed: () => {
                world.refusal = null;
                resolve({});
              },
              fail: reject,
            });
          },
        ),
    },
    lobby: { listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server, path: options.path ?? "/games/7" });
  let version = 0n;

  const settled = () =>
    act(async () => {
      await settle();
      await settle();
    });
  const callAt = (n: number): Entering => {
    const found = entering[n];
    if (!found) throw new Error(`no EnterGame call ${String(n)}`);
    return found;
  };

  return {
    ...app,
    server,
    world,
    games,
    entering,
    settled,
    /** Waits for the nth EnterGame call, from 0. */
    async entry(n = 0): Promise<Entering> {
      await vi.waitFor(() => {
        expect(entering.length).toBeGreaterThan(n);
      });
      await settled();
      return callAt(n);
    },
    async succeed(n = 0) {
      await act(async () => {
        callAt(n).succeed();
        await settle();
      });
      await settled();
    },
    async fail(error: ConnectError, n = 0) {
      await act(async () => {
        callAt(n).fail(error);
        await settle();
      });
      await settled();
    },
    async show(game: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    /** The user stream works, so the indicator has only the game's to report. */
    async serveUser() {
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({ message: { case: "waitingGames", value: {} } });
        await settle();
      });
    },
    async advance(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    async lockedScreen() {
      await screen.findByRole("heading", { name: t("game.locked.title") });
      await settled();
    },
    address: () => new URLSearchParams(app.history.location.search),
  };
}

const field = () =>
  screen.getByRole<HTMLInputElement>("textbox", {
    name: t("game.locked.code"),
  });
const submitButton = () => {
  const button = screen.queryByRole<HTMLButtonElement>("button", {
    name: t("game.locked.enter"),
  });
  if (!button) throw new Error("no submit button");
  return button;
};

async function submit(room: ReturnType<typeof setup>, code: string) {
  fireEvent.change(field(), { target: { value: code } });
  fireEvent.click(submitButton());
  await room.settled();
}

const lockedHeading = () =>
  screen.queryByRole("heading", { name: t("game.locked.title") });
const gameHeading = () => screen.queryByRole("heading", { name: "Sam’s game" });
const seated = () => pregameGame({ viewer: Seat.SEAT_1, joinCode: CODE });

const OTHER_FAILURES = [
  { code: ErrorCode.INTERNAL, key: "errors.INTERNAL" as const },
  {
    code: ErrorCode.SERVICE_UNAVAILABLE,
    key: "errors.SERVICE_UNAVAILABLE" as const,
  },
  { code: ErrorCode.TIMEOUT, key: "errors.TIMEOUT" as const },
];

describe("the screen of a locked game", () => {
  it("has its heading, the field, the button and a link to the lobby, and no name", async () => {
    const room = setup();
    await room.lockedScreen();

    expect(field().value).toBe("");
    expect(submitButton().disabled).toBe(false);
    const links = within(screen.getByRole("main")).getAllByRole("link");
    expect(links.map((link) => link.getAttribute("href"))).toContain("/");
    expect(gameHeading()).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(room.entering).toHaveLength(0);
  });

  it("does not bring up the reconnecting indicator", async () => {
    const room = setup();
    await room.lockedScreen();
    await room.serveUser();
    await room.advance(INDICATOR_DELAY_MS + 1000);

    expect(screen.queryByText(t("connection.reconnecting"))).toBeNull();
    expect(lockedHeading()).not.toBeNull();
  });
});

describe("submitting a code", () => {
  it("shows the game, with no reload, when the code is right", async () => {
    const room = setup();
    await room.lockedScreen();
    await submit(room, CODE);
    const call = await room.entry();
    expect(call.request.gameId).toBe(7n);
    expect(call.request.code).toBe(CODE);

    await room.succeed();
    await room.show(seated());

    expect(gameHeading()).not.toBeNull();
    expect(lockedHeading()).toBeNull();
    expect(room.reload).not.toHaveBeenCalled();
    expect(room.entering).toHaveLength(1);
  });

  it("says a wrong code is wrong, as an alert, and keeps what was typed", async () => {
    const room = setup();
    await room.lockedScreen();
    await submit(room, "zzz9");
    await room.entry();
    await room.fail(serverError(ErrorCode.WRONG_JOIN_CODE));

    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.WRONG_JOIN_CODE"),
    );
    expect(field().value).toBe("zzz9");
    expect(submitButton().disabled).toBe(false);
    expect(lockedHeading()).not.toBeNull();
  });

  it("can be tried again after a wrong code", async () => {
    const room = setup();
    await room.lockedScreen();
    await submit(room, "ZZZ9");
    await room.entry();
    await room.fail(serverError(ErrorCode.WRONG_JOIN_CODE));
    await submit(room, CODE);
    const second = await room.entry(1);
    expect(second.request.code).toBe(CODE);

    await room.succeed(1);
    await room.show(seated());
    expect(gameHeading()).not.toBeNull();
  });

  it("disables the button while the call is out, and a second submit calls nothing", async () => {
    const room = setup();
    await room.lockedScreen();
    await submit(room, CODE);
    await room.entry();

    expect(submitButton().disabled).toBe(true);
    const form = field().closest("form");
    if (!form) throw new Error("no form");
    fireEvent.submit(form);
    fireEvent.click(submitButton());
    await room.settled();
    expect(room.entering).toHaveLength(1);
  });

  it("says it is checking only while a code is out, in place of the last alert", async () => {
    const room = setup();
    await room.lockedScreen();
    const status = () => within(screen.getByRole("main")).getByRole("status");
    expect(status().textContent).toBe("");
    expect(screen.queryByText(t("game.locked.checking"))).toBeNull();

    await submit(room, "ZZZ9");
    await room.entry();
    expect(status().textContent).toBe(t("game.locked.checking"));
    expect(submitButton().textContent).toBe(t("game.locked.enter"));

    await room.fail(serverError(ErrorCode.WRONG_JOIN_CODE));
    expect(status().textContent).toBe("");
    expect(screen.queryByText(t("game.locked.checking"))).toBeNull();
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.WRONG_JOIN_CODE"),
    );

    await submit(room, CODE);
    await room.entry(1);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(status().textContent).toBe(t("game.locked.checking"));
    expect(submitButton().textContent).toBe(t("game.locked.enter"));
  });

  it.each(OTHER_FAILURES)(
    "shows the message and trace id of another failure: $key",
    async ({ code, key }) => {
      const room = setup();
      await room.lockedScreen();
      await submit(room, CODE);
      await room.entry();
      await room.fail(serverError(code, {}, TRACE));

      const main = within(screen.getByRole("main"));
      expect(main.getByText(t(key))).toBeTruthy();
      expect(main.getByText(TRACE)).toBeTruthy();
      expect(field().value).toBe(CODE);
      expect(submitButton().disabled).toBe(false);
    },
  );

  it("leaves being signed out to the session", async () => {
    const room = setup();
    await room.lockedScreen();
    await submit(room, CODE);
    await room.entry();
    await room.fail(serverError(ErrorCode.UNAUTHENTICATED, {}, TRACE));

    expect(screen.getByRole("link", { name: t("signIn.button") })).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText(TRACE)).toBeNull();
    expect(lockedHeading()).toBeNull();
  });

  it("shows the page of a missing game when the game is not found", async () => {
    const room = setup();
    await room.lockedScreen();
    await submit(room, CODE);
    await room.entry();
    room.world.refusal = ErrorCode.GAME_NOT_FOUND;
    await room.fail(serverError(ErrorCode.GAME_NOT_FOUND));

    expect(await screen.findByText(t("game.notFound.body"))).toBeTruthy();
    expect(lockedHeading()).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("arriving with a code in the address", () => {
  it("asks for the code, calling nothing, when the parameter is blank", async () => {
    const room = setup({ path: "/games/7?code=" });
    await room.lockedScreen();

    expect(room.entering).toHaveLength(0);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("takes a blank parameter out of the address once the game shows", async () => {
    const room = setup({ path: "/games/7?code=", refusal: null });
    await room.show(seated());
    await room.settled();

    expect(room.address().has("code")).toBe(false);
  });

  const PATH = `/games/7?code=${CODE}`;

  it("enters it once without a press, showing the loading line meanwhile, then the game", async () => {
    const room = setup({ path: PATH });
    const call = await room.entry();

    expect(call.request.gameId).toBe(7n);
    expect(call.request.code).toBe(CODE);
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(lockedHeading()).toBeNull();

    await room.succeed();
    await room.show(seated());

    expect(gameHeading()).not.toBeNull();
    expect(room.entering).toHaveLength(1);
    expect(room.address().has("code")).toBe(false);
    expect(room.history.location.pathname).toBe("/games/7");
    expect(room.history.length).toBe(1);
  });

  it("shows the screen with the code and the wrong-code alert when it is wrong", async () => {
    const room = setup({ path: PATH });
    await room.entry();
    await room.fail(serverError(ErrorCode.WRONG_JOIN_CODE));
    await room.lockedScreen();

    expect(field().value).toBe(CODE);
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.WRONG_JOIN_CODE"),
    );
    expect(submitButton().disabled).toBe(false);
    expect(room.address().has("code")).toBe(false);
    expect(room.history.location.pathname).toBe("/games/7");
    expect(room.history.length).toBe(1);

    await room.serveUser();
    await room.advance(INDICATOR_DELAY_MS + 1000);
    expect(room.entering).toHaveLength(1);
    expect(field().value).toBe(CODE);
  });

  it.each(OTHER_FAILURES)(
    "shows the screen with the code, the message and the trace id: $key",
    async ({ code, key }) => {
      const room = setup({ path: PATH });
      await room.entry();
      await room.fail(serverError(code, {}, TRACE));
      await room.lockedScreen();

      const main = within(screen.getByRole("main"));
      expect(main.getByText(t(key))).toBeTruthy();
      expect(main.getByText(TRACE)).toBeTruthy();
      expect(field().value).toBe(CODE);
      expect(room.address().has("code")).toBe(false);
      expect(room.history.length).toBe(1);
      await room.serveUser();
      await room.advance(INDICATOR_DELAY_MS + 1000);
      expect(room.entering).toHaveLength(1);
    },
  );

  it("keeps the code in the address when the call finds the person signed out", async () => {
    const room = setup({ path: PATH });
    await room.entry();
    await room.fail(serverError(ErrorCode.UNAUTHENTICATED, {}, TRACE));

    const link = await screen.findByRole("link", { name: t("signIn.button") });
    expect(room.address().get("code")).toBe(CODE);
    expect(room.history.location.pathname).toBe("/games/7");
    const href = new URL(link.getAttribute("href") ?? "", "http://site.test");
    expect(href.searchParams.get("return_to")).toBe(PATH);
    expect(screen.queryByText(TRACE)).toBeNull();
    expect(room.entering).toHaveLength(1);
  });

  it("shows the page of a missing game, and drops the code, when the call finds none", async () => {
    const room = setup({ path: PATH });
    await room.entry();
    room.world.refusal = ErrorCode.GAME_NOT_FOUND;
    await room.fail(serverError(ErrorCode.GAME_NOT_FOUND));

    expect(await screen.findByText(t("game.notFound.body"))).toBeTruthy();
    await room.settled();
    expect(room.address().has("code")).toBe(false);
    expect(room.history.length).toBe(1);
    expect(room.entering).toHaveLength(1);
  });

  it.each([
    {
      name: "the person may open the locked game",
      game: seated,
    },
    {
      name: "the game is not locked",
      game: () => pregameGame({}),
    },
  ])("makes no call when $name, and drops the code", async ({ game }) => {
    const room = setup({ path: PATH, refusal: null });
    await room.show(game());
    await room.settled();

    expect(gameHeading()).not.toBeNull();
    expect(room.entering).toHaveLength(0);
    expect(room.address().has("code")).toBe(false);
    expect(room.history.location.pathname).toBe("/games/7");
    expect(room.history.length).toBe(1);
  });

  it("takes out the code alone, leaving the rest of the query", async () => {
    const room = setup({ path: `/games/7?code=${CODE}&x=y`, refusal: null });
    await room.show(seated());
    await room.settled();

    expect(room.address().has("code")).toBe(false);
    expect(room.address().get("x")).toBe("y");
    expect(room.history.length).toBe(1);
  });

  it("is sent to sign-in, when signed out, with a return_to that holds the code", async () => {
    const room = setup({ path: PATH, signedOut: true });
    const link = await screen.findByRole("link", { name: t("signIn.button") });
    await room.settled();

    const href = new URL(link.getAttribute("href") ?? "", "http://site.test");
    expect(href.pathname).toBe("/api/auth/sign-in");
    expect(href.searchParams.get("return_to")).toBe(PATH);
    expect(room.address().get("code")).toBe(CODE);
    expect(room.entering).toHaveLength(0);
  });
});

describe("being removed from a locked game while its page shows", () => {
  async function remove(room: ReturnType<typeof setup>) {
    await act(async () => {
      room.world.refusal = ErrorCode.GAME_LOCKED;
      room.games.fail(serverError(ErrorCode.GAME_LOCKED));
      await settle();
    });
    await room.lockedScreen();
  }

  it("shows the locked screen without a reload, where the new code lets them in", async () => {
    const room = setup({ refusal: null });
    await room.show(seated());
    expect(gameHeading()).not.toBeNull();

    await remove(room);

    expect(gameHeading()).toBeNull();
    expect(screen.queryByText(CODE)).toBeNull();
    expect(room.reload).not.toHaveBeenCalled();
    await room.serveUser();
    await room.advance(INDICATOR_DELAY_MS + 1000);
    expect(screen.queryByText(t("connection.reconnecting"))).toBeNull();

    await submit(room, "M9QR");
    const call = await room.entry();
    expect(call.request.code).toBe("M9QR");
    await room.succeed();
    await room.show(pregameGame({}));

    expect(gameHeading()).not.toBeNull();
    expect(lockedHeading()).toBeNull();
    expect(room.reload).not.toHaveBeenCalled();
  });

  it("does not give the code of the arrival again", async () => {
    const room = setup({ path: `/games/7?code=${CODE}` });
    await room.entry();
    await room.succeed();
    await room.show(seated());

    await remove(room);

    await room.serveUser();
    await room.advance(INDICATOR_DELAY_MS + 1000);
    expect(room.entering).toHaveLength(1);
    expect(lockedHeading()).not.toBeNull();
  });
});
