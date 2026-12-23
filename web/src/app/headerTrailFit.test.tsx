// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";
import {
  resetObservedSize,
  resizeObserved,
  setObservedSizeOf,
} from "../test/resizeObserver";

afterEach(() => {
  resetObservedSize();
});

const NAME = "Ada";

function setup(path: string) {
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ displayName: NAME }) }),
      watchUser: users.handler,
    },
    game: { watchGame: games.handler },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server, path });
  return {
    ...app,
    users,
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: NAME }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        await settle();
      });
    },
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
  };
}

const label = () => t("header.trail.label");
const isTrail = (el: Element) =>
  el.tagName === "NAV" && el.getAttribute("aria-label") === label();
const isBox = (el: Element) =>
  el.tagName !== "NAV" &&
  el.firstElementChild !== null &&
  isTrail(el.firstElementChild);

/** Gives the box and the trail widths a test can change later. */
function widths(box: number, trail: number) {
  const boxSize = { width: box, height: 20 };
  const trailSize = { width: trail, height: 20 };
  setObservedSizeOf(isBox, boxSize);
  setObservedSizeOf(isTrail, trailSize);
  return {
    async report(nextBox: number, nextTrail: number) {
      boxSize.width = nextBox;
      trailSize.width = nextTrail;
      await act(async () => {
        resizeObserved();
        await settle();
      });
    },
  };
}

const navElement = () =>
  document.querySelector<HTMLElement>(`nav[aria-label="${label()}"]`);
const trailByRole = () => screen.queryByRole("navigation", { name: label() });
const lobbyLink = () =>
  screen.queryByRole("link", { name: t("header.brand.lobby") });

function expectShown() {
  const nav = trailByRole();
  expect(nav).toBeTruthy();
  expect(lobbyLink()).toBeTruthy();
  const el = navElement() as HTMLElement;
  expect(el.hasAttribute("inert")).toBe(false);
  expect(el.hasAttribute("aria-hidden")).toBe(false);
}

function expectHidden() {
  expect(trailByRole()).toBeNull();
  expect(lobbyLink()).toBeNull();
  const el = navElement();
  expect(el).toBeTruthy();
  expect(el?.hasAttribute("inert")).toBe(true);
  expect(el?.getAttribute("aria-hidden")).toBe("true");
  expect(el?.textContent).toContain(t("header.brand.lobby"));
}

const pages = ["/games/7", "/settings", "/history", "/guide"];

describe("the header's trail and its fit", () => {
  it.each(pages)("is reachable at %s when the box is wider", async (path) => {
    widths(500, 300);
    const s = setup(path);
    await s.load();
    expectShown();
  });

  it.each(pages)(
    "is reachable at %s when box and trail are equal",
    async (path) => {
      widths(300, 300);
      const s = setup(path);
      await s.load();
      expectShown();
    },
  );

  it.each(pages)(
    "is out of reach at %s when the box is narrower",
    async (path) => {
      widths(299, 300);
      const s = setup(path);
      await s.load();
      expectHidden();
    },
  );

  it("is out of reach when the box is 0 wide and the trail is not", async () => {
    setObservedSizeOf(isBox, { width: 0, height: 20 });
    const s = setup("/games/7");
    await s.load();
    expectHidden();
  });

  it("leaves the brand's menu, Next Game and the account button reachable when hidden", async () => {
    widths(100, 300);
    const s = setup("/games/7");
    await s.load();
    await s.waiting([9n]);
    expectHidden();

    const banner = screen.getAllByRole("banner")[0] as HTMLElement;
    fireEvent.click(
      within(banner).getByRole("button", { name: t("header.brand.menu") }),
    );
    expect(
      within(banner).getByRole("link", { name: t("header.brand.lobby") }),
    ).toBeTruthy();
    expect(
      within(banner).getByRole("link", {
        name: t("header.nextGame.spoken", { count: 1 }),
      }),
    ).toBeTruthy();
    expect(
      within(banner).getByRole("button", {
        name: t("header.account.menu", { name: NAME }),
      }),
    ).toBeTruthy();
  });

  it("shows again when a later report gives the box room, and hides again when it does not", async () => {
    const w = widths(100, 300);
    const s = setup("/games/7");
    await s.load();
    expectHidden();

    await w.report(300, 300);
    expectShown();

    await w.report(299, 300);
    expectHidden();

    await w.report(400, 300);
    expectShown();
  });

  it("follows the trail's width when the page changes", async () => {
    const boxSize = { width: 300, height: 20 };
    setObservedSizeOf(isBox, boxSize);
    setObservedSizeOf(
      (el) => isTrail(el) && el.textContent.includes("1234567"),
      { width: 400, height: 20 },
    );
    setObservedSizeOf(isTrail, { width: 200, height: 20 });

    const s = setup("/settings");
    await s.load();
    expectShown();

    await act(async () => {
      s.history.push("/games/1234567");
      await settle();
    });
    await act(async () => {
      resizeObserved();
      await settle();
    });
    expect(navElement()?.textContent).toContain("1234567");
    expectHidden();
  });
});
