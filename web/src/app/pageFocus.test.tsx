// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import {
  biddingGame,
  cards,
  finishedGame,
  playingGame,
  pregameGame,
  trumpGame,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** Every call of `focus`, with what it was called on. */
let focusCalls = vi.spyOn(HTMLElement.prototype, "focus");

beforeEach(() => {
  focusCalls = vi.spyOn(HTMLElement.prototype, "focus");
});

afterEach(() => {
  focusCalls.mockRestore();
});

function setup(path: string) {
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ admin: true }) }),
      watchUser: users.handler,
    },
    game: { watchGame: games.handler },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: { searchUsers: () => ({ users: [] }), listAuditLog: () => ({}) },
  });
  const app = renderApp({ server, path });
  let version = 0n;
  const flush = () =>
    act(async () => {
      await settle();
    });
  return {
    ...app,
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
    /** The user stream's list of waiting games, which brings "Next Game". */
    async waiting(ids: readonly bigint[]) {
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [...ids], token: "w" },
          },
        });
        await settle();
      });
    },
    /** Sends a game on the open stream, as the next version. */
    async show(snapshot: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      version++;
      snapshot.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: snapshot } });
        await settle();
      });
    },
  };
}

const lobby = () => t("header.brand.lobby");
const admin = () => t("header.brand.admin");
const game = (id: string) => t("header.trail.game", { id });

const accountButton = () =>
  screen.getByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
const brandButton = () =>
  screen.getByRole("button", { name: t("header.brand.menu") });
const menuLink = (button: HTMLElement, name: string) =>
  within(button.nextElementSibling as HTMLElement).getByRole("link", { name });

/** The element that holds the page, named after it. */
const holder = (name: string) => screen.getByRole("group", { name });

/** The calls that gave the focus to the element holding the page. */
const holderFocused = (element: HTMLElement) =>
  focusCalls.mock.contexts.filter((context) => context === element).length;

/** The viewer's turn to play, with two of their three cards playable. */
const toPlay = () =>
  playingGame({
    viewer: Seat.SEAT_1,
    toAct: Seat.SEAT_1,
    leader: Seat.SEAT_4,
    hand: cards("2S 9H KC"),
    plays: cards("3H"),
    playable: cards("9H KC"),
  });

/** The cards in the hand that are controls, in the order shown. */
const playableCards = () =>
  within(screen.getByRole("list", { name: t("table.hand") })).getAllByRole(
    "button",
  );

/** Follows a link as a person does: it has the focus when it is chosen. */
function follow(link: HTMLElement) {
  link.focus();
  fireEvent.click(link);
}

function choose(button: () => HTMLElement, item: string) {
  fireEvent.click(button());
  follow(menuLink(button(), item));
}

function expectAtStartOf(name: string) {
  const element = holder(name);
  expect(document.activeElement).toBe(element);
  // Focusable by script, and not by Tab.
  expect(element.getAttribute("tabindex")).toBe("-1");
  const calls = focusCalls.mock.calls.filter(
    (_call, index) => focusCalls.mock.contexts[index] === element,
  );
  expect(calls.at(-1)?.[0]).toMatchObject({ preventScroll: true });
}

describe("moving to another page puts the focus at its start", () => {
  it.each([
    ["/", t("header.brand.guide")],
    ["/", t("header.history")],
    ["/", t("header.stats")],
    ["/", t("header.brand.admin")],
    ["/settings", t("header.brand.lobby")],
    ["/no/such/page", t("header.brand.lobby")],
  ])("from %s, by %s in the brand's menu", async (path, item) => {
    const s = setup(path);
    await s.load();
    choose(brandButton, item);
    await s.flush();
    expectAtStartOf(item);
  });

  it("by Settings in the account menu", async () => {
    const s = setup("/");
    await s.load();
    choose(accountButton, t("header.settings"));
    await s.flush();
    expectAtStartOf(t("header.settings"));
  });

  it.each(["/settings", "/games/7", "/admin/audit"])(
    "by the trail's Lobby link at %s",
    async (path) => {
      const s = setup(path);
      await s.load();
      follow(
        within(
          screen.getByRole("navigation", { name: t("header.trail.label") }),
        ).getByRole("link", { name: lobby() }),
      );
      await s.flush();
      expectAtStartOf(lobby());
    },
  );

  it("by the link to the lobby within the not-found page", async () => {
    const s = setup("/no/such/page");
    await s.load();
    follow(screen.getByRole("link", { name: t("notFound.lobby") }));
    await s.flush();
    expectAtStartOf(lobby());
  });

  it("by a link between the admin sections, which share a name", async () => {
    const s = setup("/admin/users");
    await s.load();
    follow(screen.getByRole("link", { name: t("admin.sections.audit") }));
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/audit");
    expectAtStartOf(admin());
  });

  it("by Admin in the brand's menu at another admin page", async () => {
    const s = setup("/admin/audit");
    await s.load();
    choose(brandButton, admin());
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/users");
    expectAtStartOf(admin());
  });

  it("by Next Game, from one game to another", async () => {
    const s = setup("/games/7");
    await s.load();
    await s.waiting([9n]);
    follow(
      screen.getByRole("link", {
        name: t("header.nextGame.spoken", { count: 1 }),
      }),
    );
    await s.flush();
    expectAtStartOf(game("9"));
  });

  it("by going back, and forward again", async () => {
    const s = setup("/history");
    await s.load();
    choose(accountButton, t("header.settings"));
    await s.flush();

    accountButton().focus();
    await act(async () => {
      s.history.back();
      await settle();
    });
    expectAtStartOf(t("header.history"));

    accountButton().focus();
    await act(async () => {
      s.history.forward();
      await settle();
    });
    expectAtStartOf(t("header.settings"));
  });
});

describe("the focus is not moved to the page", () => {
  it.each([
    ["/", t("header.brand.lobby")],
    ["/settings", t("header.settings")],
    ["/games/7", t("header.trail.game", { id: "7" })],
    ["/no/such/page", t("notFound.title")],
    ["/admin", t("header.brand.admin")],
  ])("on the first load of %s", async (path, name) => {
    const s = setup(path);
    await s.load();
    await s.flush();
    expect(holderFocused(holder(name))).toBe(0);
    expect(document.activeElement).not.toBe(holder(name));
  });

  it("when a game's phase changes at the same address", async () => {
    const s = setup("/games/7");
    await s.load();
    const bidding = () =>
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        hand: cards("2S 9H KC"),
      });
    for (const next of [
      pregameGame({ viewer: Seat.SEAT_1 }),
      bidding(),
      finishedGame({ viewer: Seat.SEAT_1 }),
    ]) {
      accountButton().focus();
      await s.show(next);
      expect(document.activeElement).toBe(accountButton());
    }
    expect(holderFocused(holder(game("7")))).toBe(0);
  });

  it("when only the query changes", async () => {
    const s = setup("/settings");
    await s.load();
    accountButton().focus();
    await act(async () => {
      s.history.push("/settings?x=1");
      await settle();
    });
    expect(s.history.location.search).toBe("?x=1");
    expect(document.activeElement).toBe(accountButton());
    expect(holderFocused(holder(t("header.settings")))).toBe(0);
  });

  it("when an invite code is taken out of a game's address", async () => {
    const s = setup("/games/7?code=K7M4");
    await s.load();
    accountButton().focus();
    await s.show(pregameGame({ viewer: Seat.SEAT_1, joinCode: "K7M4" }));
    await s.flush();
    expect(s.history.location.search).toBe("");
    expect(document.activeElement).toBe(accountButton());
    expect(holderFocused(holder(game("7")))).toBe(0);
  });

  it("again, once the table has taken it for the bid's box", async () => {
    const s = setup("/");
    await s.load();
    await s.waiting([7n]);
    follow(
      screen.getByRole("link", {
        name: t("header.nextGame.spoken", { count: 1 }),
      }),
    );
    await s.flush();
    expectAtStartOf(game("7"));

    const bidding = () =>
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        hand: cards("2S 9H KC"),
      });
    const bidField = () =>
      screen.getByRole("textbox", { name: t("table.panel.bid.label") });
    await s.show(bidding());
    expect(document.activeElement).toBe(bidField());
    await s.show(bidding());
    await s.flush();
    expect(document.activeElement).toBe(bidField());
    expect(holderFocused(holder(game("7")))).toBe(1);
  });
});

describe("after moving to a page, its own controls take the focus", () => {
  const WAYS = ["from the lobby", "by Next Game"] as const;

  /** Moves from the lobby to game 7, whose page then has the focus. */
  async function arrive(way: (typeof WAYS)[number]) {
    const s = setup("/");
    await s.load();
    if (way === "by Next Game") {
      await s.waiting([7n]);
      follow(
        screen.getByRole("link", {
          name: t("header.nextGame.spoken", { count: 1 }),
        }),
      );
    } else {
      await act(async () => {
        s.history.push("/games/7");
        await settle();
      });
    }
    await s.flush();
    expectAtStartOf(game("7"));
    return s;
  }

  it.each(WAYS)("the first playable card, %s", async (way) => {
    const s = await arrive(way);
    await s.show(toPlay());
    expect(playableCards()).toHaveLength(2);
    expect(document.activeElement).toBe(playableCards()[0]);
  });

  it.each(WAYS)("the first trump choice, %s", async (way) => {
    const s = await arrive(way);
    await s.show(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    const choices = within(
      screen.getByRole("region", { name: t("table.panel.trump.title") }),
    )
      .getAllByRole("button")
      .filter((button) => button.hasAttribute("aria-pressed"));
    expect(document.activeElement).toBe(choices[0]);
  });

  it.each(WAYS)("the heading of a game not yet started, %s", async (way) => {
    const s = await arrive(way);
    const snapshot = pregameGame({ viewer: Seat.SEAT_1 });
    await s.show(snapshot);
    expect(document.activeElement).toBe(
      screen.getByRole("heading", { level: 1, name: snapshot.name }),
    );
  });
});

describe("the viewer's turn to play coming in a game on screen", () => {
  async function waitingForTurn() {
    const s = setup("/games/7");
    await s.load();
    await s.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_4,
        leader: Seat.SEAT_4,
        hand: cards("2S 9H KC"),
      }),
    );
    return s;
  }

  it("puts the focus on the first playable card when the page has it", async () => {
    const s = await waitingForTurn();
    act(() => {
      holder(game("7")).focus();
    });
    expect(document.activeElement).toBe(holder(game("7")));
    await s.show(toPlay());
    expect(playableCards()).toHaveLength(2);
    expect(document.activeElement).toBe(playableCards()[0]);
  });

  it("leaves the focus on a control that has it", async () => {
    const s = await waitingForTurn();
    act(() => {
      brandButton().focus();
    });
    await s.show(toPlay());
    expect(playableCards()).toHaveLength(2);
    expect(document.activeElement).toBe(brandButton());
  });
});

describe("choosing the page already shown from a menu", () => {
  it.each([
    ["/", "brand", t("header.brand.lobby")],
    ["/guide", "brand", t("header.brand.guide")],
    ["/history", "brand", t("header.history")],
    ["/stats", "brand", t("header.stats")],
    ["/admin/users", "brand", t("header.brand.admin")],
    ["/settings", "account", t("header.settings")],
  ])(
    "at %s closes the menu and leaves the focus on the %s button",
    async (path, menu, item) => {
      const s = setup(path);
      await s.load();
      const button = menu === "brand" ? brandButton : accountButton;
      choose(button, item);
      await s.flush();
      expect(s.history.location.pathname).toBe(path);
      expect(button().getAttribute("aria-expanded")).toBe("false");
      expect(document.activeElement).toBe(button());
      expect(holderFocused(holder(item))).toBe(0);
    },
  );
});
