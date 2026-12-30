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
import { renderApp, t } from "../test/renderApp";

// The title the page is served with, which jsdom does not load by itself.
beforeEach(() => {
  document.title = new DOMParser().parseFromString(page, "text/html").title;
});

const titled = (name: string) => `${name} · Nommie`;
const game = (id: string) => t("header.trail.game", { id });

function setup(path: string, options: { signedOut?: boolean } = {}) {
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => {
        if (options.signedOut) throw serverError(ErrorCode.UNAUTHENTICATED);
        return { user: aUser({ admin: true }) };
      },
      watchUser: users.handler,
    },
    game: { watchGame: games.handler },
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
    ["/admin/users", t("header.brand.admin")],
    ["/games/12", game("12")],
    ["/no/such/page", t("notFound.title")],
  ])("at %s is the page's name, %s, then Nommie", async (path, name) => {
    const s = setup(path);
    await s.load();
    expect(document.title).toBe(titled(name));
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
});

describe("the window's title when signed out", () => {
  it("is Nommie", async () => {
    setup("/settings", { signedOut: true });
    await screen.findByText(t("signIn.prompt"));
    expect(document.title).toBe("Nommie");
  });

  it("is Nommie after signing out", async () => {
    const s = setup("/settings");
    await s.load();
    expect(document.title).not.toBe("Nommie");

    fireEvent.click(accountButton());
    fireEvent.click(screen.getByRole("button", { name: t("header.signOut") }));
    await screen.findByText(t("signIn.prompt"));
    expect(document.title).toBe("Nommie");
  });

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
