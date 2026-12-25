// @vitest-environment jsdom
// The server ends a session's streams cleanly. What the page does next is
// decided by how the streams it opens again are answered.
import type { HandlerContext } from "@connectrpc/connect";
import { act, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { Seat } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type DrivenStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/**
 * Longer than the first back-off, and far shorter than the silence after
 * which the page itself gives a new stream up.
 */
const BACK_OFF_MS = 1_000;

let observer: MutationObserver | undefined;
afterEach(() => {
  observer?.disconnect();
});

/** Records whether sign-in has been on the page at any time. */
function watchForSignIn() {
  const seen = { signIn: false };
  observer = new MutationObserver(() => {
    if (document.body.textContent.includes(t("signIn.prompt"))) {
      seen.signIn = true;
    }
  });
  observer.observe(document.body, {
    childList: true,
    subtree: true,
    characterData: true,
  });
  return seen;
}

function setup(path: string) {
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const lobbies: LobbyStreams = driveStreams();
  const session = { ended: false };
  const refused = { streams: 0 };

  /** A stream's handler that refuses once the cookie's session has ended. */
  function guarded<Req, Res>(streams: DrivenStreams<Req, Res>) {
    return async function* (request: Req, context: HandlerContext) {
      if (session.ended) {
        refused.streams++;
        throw serverError(ErrorCode.UNAUTHENTICATED);
      }
      yield* streams.handler(request, context);
    };
  }

  const server = createFakeServer({
    user: {
      getMe: () => {
        if (session.ended) throw serverError(ErrorCode.UNAUTHENTICATED);
        return { user: aUser() };
      },
      watchUser: guarded(users),
    },
    game: { watchGame: guarded(games) },
    lobby: {
      watchLobby: guarded(lobbies),
      listFinishedGames: noFinishedGames,
    },
  });
  const app = renderApp({ server, path });
  return {
    ...app,
    users,
    games,
    lobbies,
    session,
    refused,
    run: (ms = 0) => act(() => app.clock.advance(ms)),
  };
}

type Setup = ReturnType<typeof setup>;

interface Page {
  readonly name: string;
  readonly path: string;
  /** The streams the page holds open. */
  readonly streams: (
    s: Setup,
  ) => readonly { open: () => number; end: () => void; opened: () => number }[];
  /** Each of those streams delivers, and the page shows itself. */
  readonly deliver: (s: Setup) => Promise<void>;
}

const handle = (streams: {
  open: () => number;
  end: () => void;
  requests: readonly unknown[];
}) => ({
  open: streams.open,
  end: streams.end,
  opened: () => streams.requests.length,
});

async function deliverUser(s: Setup) {
  s.users.send({
    message: { case: "waitingGames", value: { gameIds: [], token: "u" } },
  });
  await s.run();
}

const PAGES: readonly Page[] = [
  {
    name: "the lobby",
    path: "/",
    streams: (s) => [handle(s.users), handle(s.lobbies)],
    async deliver(s) {
      await deliverUser(s);
      s.lobbies.send({ message: { case: "lists", value: { token: "l" } } });
      await s.run();
    },
  },
  {
    name: "a game room",
    path: "/games/7",
    streams: (s) => [handle(s.users), handle(s.games)],
    async deliver(s) {
      await deliverUser(s);
      const game = pregameGame({ viewer: Seat.SEAT_1 });
      game.version = 1n;
      s.games.send({ message: { case: "snapshot", value: game } });
      await s.run();
    },
  },
  {
    name: "the settings page",
    path: "/settings",
    streams: (s) => [handle(s.users)],
    deliver: deliverUser,
  },
];

async function loaded(page: Page) {
  const s = setup(page.path);
  await screen.findByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
  await vi.waitFor(() => {
    for (const stream of page.streams(s)) {
      expect(stream.open()).toBe(1);
    }
  });
  return s;
}

/** The server ends every stream of the page, as it does a session's. */
async function endStreams(s: Setup, page: Page) {
  for (const stream of page.streams(s)) {
    stream.end();
  }
  await s.run();
}

describe.each(PAGES)("$name, whose streams the server ends", (page) => {
  it.each([
    ["after they have delivered", true],
    ["before they have delivered anything", false],
  ])(
    "shows sign-in with no reload when the session has ended, %s",
    async (_when, delivered) => {
      const s = await loaded(page);
      if (delivered) await page.deliver(s);
      s.session.ended = true;
      await endStreams(s, page);
      // A stream that had delivered nothing waits out its back-off first.
      await s.run(delivered ? 0 : BACK_OFF_MS);

      expect(screen.getByText(t("signIn.prompt"))).toBeTruthy();
      expect(s.refused.streams).toBeGreaterThan(0);
      expect(s.reload).not.toHaveBeenCalled();
      expect(screen.queryByRole("alert")).toBeNull();

      // Nothing goes on asking once signed out.
      const refused = s.refused.streams;
      await s.run(120_000);
      expect(s.refused.streams).toBe(refused);
    },
  );

  it.each([
    ["after they have delivered", true],
    ["before they have delivered anything", false],
  ])(
    "carries on, never showing sign-in, when the browser holds a newer session, %s",
    async (_when, delivered) => {
      const s = await loaded(page);
      if (delivered) await page.deliver(s);
      const seen = watchForSignIn();
      await endStreams(s, page);
      await s.run(delivered ? 0 : BACK_OFF_MS);

      for (const stream of page.streams(s)) {
        expect(stream.opened()).toBe(2);
        expect(stream.open()).toBe(1);
      }
      await page.deliver(s);
      await act(async () => {
        await settle();
      });
      expect(seen.signIn).toBe(false);
      expect(s.history.location.pathname).toBe(page.path);
      expect(s.reload).not.toHaveBeenCalled();
      expect(screen.queryByRole("alert")).toBeNull();
      expect(
        screen.getByRole("button", {
          name: t("header.account.menu", { name: "Ada" }),
        }),
      ).toBeTruthy();
    },
  );
});
