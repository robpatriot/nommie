// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import page from "../../index.html?raw";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

// The title the page is served with, which jsdom does not load by itself.
beforeEach(() => {
  document.title = new DOMParser().parseFromString(page, "text/html").title;
});

const titled = (name: string) => `${name} · Nommie`;
const game = (id: string) => t("header.trail.game", { id });

function setup(
  path: string,
  options: { signedOut?: boolean; refusal?: ErrorCode } = {},
) {
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const refusal = options.refusal;
  const server = createFakeServer({
    user: {
      getMe: () => {
        if (options.signedOut) throw serverError(ErrorCode.UNAUTHENTICATED);
        return { user: aUser({ admin: true }) };
      },
      watchUser: users.handler,
    },
    game: {
      watchGame:
        refusal === undefined
          ? games.handler
          : () => {
              throw serverError(refusal);
            },
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: { searchUsers: () => ({ users: [] }), listAuditLog: () => ({}) },
  });
  const app = renderApp({ server, path });
  const flush = () =>
    act(async () => {
      await settle();
    });
  return {
    ...app,
    users,
    games,
    flush,
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await flush();
    },
  };
}

const accountButton = () =>
  screen.getByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
const brandButton = () =>
  screen.getByRole("button", { name: t("header.brand.menu") });
const menuLink = (button: HTMLElement, name: string) =>
  within(button.nextElementSibling as HTMLElement).getByRole("link", { name });

describe("the window's title when signed in", () => {
  it.each([
    ["/", t("header.brand.lobby")],
    ["/settings", t("header.settings")],
    ["/history", t("header.history")],
    ["/stats", t("header.stats")],
    ["/guide", t("header.brand.guide")],
    ["/admin", t("header.brand.admin")],
    ["/admin/users", t("header.brand.admin")],
    ["/admin/audit", t("header.brand.admin")],
    ["/admin/deploys", t("header.brand.admin")],
    ["/games/12", game("12")],
    ["/no/such/page", t("notFound.title")],
    ["/admin/no-such-page", t("notFound.title")],
    ["/games/abc", t("notFound.title")],
    ["/games/0", t("notFound.title")],
    ["/games/-3", t("notFound.title")],
    ["/games/9223372036854775808", t("notFound.title")],
    ["/settings/x", t("notFound.title")],
    ["/games/7/x", t("notFound.title")],
    ["/admin/x", t("notFound.title")],
    ["/history/x/y", t("notFound.title")],
    ["/settings/", t("header.settings")],
    ["/Settings", t("header.settings")],
    ["/games/12/", t("header.trail.game", { id: "12" })],
  ])("at %s is the page's name, %s, then Nommie", async (path, name) => {
    const s = setup(path);
    await s.load();
    expect(document.title).toBe(titled(name));
  });

  it("is Game 12 while the game has not loaded, and once it has", async () => {
    const s = setup("/games/12");
    await s.load();
    await vi.waitFor(() => {
      expect(s.games.open()).toBe(1);
    });
    expect(document.title).toBe(titled(game("12")));

    const snapshot = pregameGame({});
    snapshot.gameId = 12n;
    await act(async () => {
      s.games.send({ message: { case: "snapshot", value: snapshot } });
      await settle();
    });
    expect(screen.getByRole("heading", { name: snapshot.name })).toBeTruthy();
    expect(document.title).toBe(titled(game("12")));
  });

  it.each([
    ["is not found", ErrorCode.GAME_NOT_FOUND],
    ["is locked", ErrorCode.GAME_LOCKED],
    ["fails to load", ErrorCode.INTERNAL],
  ])("is Game 12 when the game %s", async (_what, refusal) => {
    const s = setup("/games/12", { refusal });
    await s.load();
    await s.flush();
    expect(document.title).toBe(titled(game("12")));
  });

  it("follows the page from one to the next, and back", async () => {
    const s = setup("/");
    await s.load();

    fireEvent.click(accountButton());
    fireEvent.click(menuLink(accountButton(), t("header.settings")));
    await s.flush();
    expect(document.title).toBe(titled(t("header.settings")));

    fireEvent.click(brandButton());
    fireEvent.click(menuLink(brandButton(), t("header.history")));
    await s.flush();
    expect(document.title).toBe(titled(t("header.history")));

    await act(async () => {
      s.history.back();
      await settle();
    });
    expect(document.title).toBe(titled(t("header.settings")));

    await act(async () => {
      s.history.push("/games/12");
      await settle();
    });
    expect(document.title).toBe(titled(game("12")));

    await act(async () => {
      s.history.push("/games/13");
      await settle();
    });
    expect(document.title).toBe(titled(game("13")));
  });
});

describe("every title the window takes on a move", () => {
  const settings = () => titled(t("header.settings"));
  const inGame = () => titled(game("7"));

  /** Records each value given to the title while `move` runs. */
  async function titlesDuring(move: () => void) {
    const set = vi.spyOn(Document.prototype, "title", "set");
    await act(async () => {
      move();
      await settle();
    });
    const values = set.mock.calls.map(([value]) => value);
    set.mockRestore();
    return values;
  }

  function expectOnly(values: string[], from: string, to: string) {
    expect(values.filter((value) => value !== from && value !== to)).toEqual(
      [],
    );
    expect(values.at(-1)).toBe(to);
    expect(document.title).toBe(to);
  }

  it("is only the game's or the settings', moving by address", async () => {
    const s = setup("/games/7");
    await s.load();

    const there = await titlesDuring(() => {
      s.history.push("/settings");
    });
    expectOnly(there, inGame(), settings());

    const again = await titlesDuring(() => {
      s.history.push("/games/7");
    });
    expectOnly(again, settings(), inGame());
  });

  it("is only the game's or the settings', moving by links", async () => {
    const s = setup("/games/7");
    await s.load();
    await act(async () => {
      s.users.send({
        message: {
          case: "waitingGames",
          value: { gameIds: [7n], token: "w" },
        },
      });
      await settle();
    });

    fireEvent.click(accountButton());
    const toSettings = menuLink(accountButton(), t("header.settings"));
    const there = await titlesDuring(() => {
      fireEvent.click(toSettings);
    });
    expectOnly(there, inGame(), settings());

    const nextGame = screen.getByRole("link", {
      name: t("header.nextGame.spoken", { count: 1 }),
    });
    const again = await titlesDuring(() => {
      fireEvent.click(nextGame);
    });
    expectOnly(again, settings(), inGame());
  });
});

describe("the window's title when signed out", () => {
  it.each(["/", "/settings", "/games/12", "/no/such/page"])(
    "is Nommie at %s",
    async (path) => {
      setup(path, { signedOut: true });
      await screen.findByText(t("signIn.prompt"));
      expect(document.title).toBe("Nommie");
    },
  );

  it.each(["/", "/settings", "/games/12", "/no/such/page"])(
    "is Nommie after signing out from %s",
    async (path) => {
      const s = setup(path);
      await s.load();
      expect(document.title).not.toBe("Nommie");

      fireEvent.click(accountButton());
      fireEvent.click(
        screen.getByRole("button", { name: t("header.signOut") }),
      );
      await screen.findByText(t("signIn.prompt"));
      expect(document.title).toBe("Nommie");
    },
  );

  it("is Nommie after the server ends the session", async () => {
    const s = setup("/history");
    await s.load();
    await act(async () => {
      s.users.fail(serverError(ErrorCode.UNAUTHENTICATED));
      await settle();
    });
    await screen.findByText(t("signIn.prompt"));
    expect(document.title).toBe("Nommie");
  });
});
