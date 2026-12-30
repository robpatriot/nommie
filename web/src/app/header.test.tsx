// @vitest-environment jsdom
import {
  act,
  fireEvent,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/apiError";
import { SIGN_IN_PATH } from "../api/auth";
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

const TRACE_ID = "fedcba9876543210fedcba9876543210";

afterEach(() => {
  Reflect.deleteProperty(navigator, "clipboard");
});

function setup(
  options: {
    path?: string;
    name?: string;
    signOut?: () => Promise<void>;
  } = {},
) {
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const name = options.name ?? "Ada";
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ displayName: name }) }),
      watchUser: users.handler,
    },
    game: { watchGame: games.handler },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({
    server,
    path: options.path,
    signOut: options.signOut,
  });
  return {
    ...app,
    server,
    users,
    games,
    name,
    /** Waits for the app to load for the person. */
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
    },
    /** The user stream's list of waiting games. */
    async waiting(ids: readonly bigint[], token = "w") {
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [...ids], token },
          },
        });
        await settle();
      });
    },
  };
}

// The page's own header comes after the app's, and has the same role.
const banner = () => {
  const first = screen.getAllByRole("banner")[0];
  if (!first) throw new Error("no header");
  return first;
};
const brandButton = () =>
  within(banner()).getByRole<HTMLButtonElement>("button", {
    name: t("header.brand.menu"),
  });
const accountButton = (name = "Ada") =>
  within(banner()).getByRole<HTMLButtonElement>("button", {
    name: t("header.account.menu", { name }),
  });
const trail = () =>
  screen.queryByRole("navigation", { name: t("header.trail.label") });
const nextGame = (count: number) =>
  within(banner()).queryByRole("link", {
    name: t("header.nextGame.spoken", { count }),
  });
/** Every link the header holds apart from the open menus' and the trail's. */
const bannerLinks = () =>
  within(banner())
    .queryAllByRole("link")
    .filter((link) => !trail()?.contains(link));

describe("the header", () => {
  describe("the brand's menu", () => {
    it("opens a list holding the link Lobby to the lobby, and closes when pressed again", async () => {
      const s = setup({ path: "/no/such/page" });
      await s.load();

      fireEvent.click(brandButton());
      expect(brandButton().getAttribute("aria-expanded")).toBe("true");
      const link = within(banner()).getByRole("link", {
        name: t("header.brand.lobby"),
      });
      expect(link.getAttribute("href")).toBe("/");

      fireEvent.click(brandButton());
      expect(brandButton().getAttribute("aria-expanded")).toBe("false");
      expect(
        within(banner()).queryByRole("link", { name: t("header.brand.lobby") }),
      ).toBeNull();
    });

    it("marks the Lobby link as the current page at the lobby", async () => {
      const s = setup({ path: "/" });
      await s.load();
      fireEvent.click(brandButton());
      expect(
        within(banner())
          .getByRole("link", { name: t("header.brand.lobby") })
          .getAttribute("aria-current"),
      ).toBe("page");
    });

    it("does not mark the Lobby link as the current page elsewhere", async () => {
      const s = setup({ path: "/games/7" });
      await s.load();
      fireEvent.click(brandButton());
      const menu = brandButton().parentElement as HTMLElement;
      expect(
        within(menu)
          .getByRole("link", { name: t("header.brand.lobby") })
          .getAttribute("aria-current"),
      ).toBeNull();
    });
  });

  describe("an open menu", () => {
    const menus = [
      ["the brand's", brandButton],
      ["the account's", () => accountButton()],
    ] as const;

    it("closes on choosing an item", async () => {
      const s = setup({ path: "/no/such/page" });
      await s.load();
      fireEvent.click(brandButton());
      fireEvent.click(
        within(banner()).getByRole("link", { name: t("header.brand.lobby") }),
      );
      await s.waiting([]);
      expect(brandButton().getAttribute("aria-expanded")).toBe("false");
    });

    it.each(menus)(
      "closes on a pointer press outside %s",
      async (_which, button) => {
        const s = setup();
        await s.load();
        fireEvent.click(button());
        expect(button().getAttribute("aria-expanded")).toBe("true");
        fireEvent.pointerDown(document.body);
        expect(button().getAttribute("aria-expanded")).toBe("false");
      },
    );

    it.each(menus)(
      "closes on Escape, which returns the focus to %s button",
      async (_which, button) => {
        const s = setup();
        await s.load();
        fireEvent.click(button());
        const panel = button().nextElementSibling as HTMLElement;
        const inside = panel.querySelector<HTMLElement>("a, button");
        inside?.focus();
        expect(document.activeElement).toBe(inside);

        fireEvent.keyDown(document.activeElement ?? document.body, {
          key: "Escape",
        });
        expect(button().getAttribute("aria-expanded")).toBe("false");
        expect(document.activeElement).toBe(button());
      },
    );

    it("is closed by opening the other", async () => {
      const s = setup();
      await s.load();
      fireEvent.click(brandButton());
      expect(brandButton().getAttribute("aria-expanded")).toBe("true");

      fireEvent.click(accountButton());
      expect(accountButton().getAttribute("aria-expanded")).toBe("true");
      expect(brandButton().getAttribute("aria-expanded")).toBe("false");

      fireEvent.click(brandButton());
      expect(brandButton().getAttribute("aria-expanded")).toBe("true");
      expect(accountButton().getAttribute("aria-expanded")).toBe("false");
    });
  });

  describe("the trail", () => {
    it("shows in a game's room as a navigation named Breadcrumb, with the link Lobby and Game {id} as the current page", async () => {
      const s = setup({ path: "/games/7" });
      await s.load();
      const nav = trail() as HTMLElement;
      expect(nav).toBeTruthy();
      expect(
        within(nav)
          .getByRole("link", { name: t("header.brand.lobby") })
          .getAttribute("href"),
      ).toBe("/");
      const here = within(nav).getByText(t("header.trail.game", { id: "7" }));
      expect(here.getAttribute("aria-current")).toBe("page");
    });

    it.each([
      ["the lobby", "/"],
      ["a game id of letters", "/games/abc"],
    ])("is not there at %s", async (_where, path) => {
      const s = setup({ path });
      await s.load();
      expect(trail()).toBeNull();
    });
  });

  describe("the account menu", () => {
    it.each([
      ["Ada Lovelace", "AL"],
      ["😀 Bob", "😀B"],
    ])(
      "shows the initials of %j, %s, on a button named by the person",
      async (name, letters) => {
        const s = setup({ name });
        await s.load();
        const button = accountButton(name);
        expect(button.textContent).toBe(letters);
        expect(button.getAttribute("aria-expanded")).toBe("false");
      },
    );

    it("holds, once open, the label Signed in as, the display name and the button Sign out", async () => {
      const s = setup({ name: "Grace Hopper" });
      await s.load();
      fireEvent.click(accountButton("Grace Hopper"));

      const panel = accountButton("Grace Hopper")
        .nextElementSibling as HTMLElement;
      expect(
        within(panel).getByText(t("header.account.signedInAs")),
      ).toBeTruthy();
      expect(within(panel).getByText("Grace Hopper")).toBeTruthy();
      expect(
        within(panel).getByRole("button", { name: t("header.signOut") }),
      ).toBeTruthy();
    });
  });
});

describe("signing out", () => {
  async function signedIn(options: Parameters<typeof setup>[0] = {}) {
    const s = setup(options);
    await s.load();
    fireEvent.click(accountButton());
    return s;
  }
  const signOutButton = () =>
    screen.getByRole("button", { name: t("header.signOut") });

  function returnTo(): string | null {
    const href =
      screen
        .getByRole("link", { name: t("signIn.button") })
        .getAttribute("href") ?? "";
    const url = new URL(href, "http://localhost");
    expect(url.pathname).toBe(SIGN_IN_PATH);
    return url.searchParams.get("return_to");
  }

  it("shows sign-in at the same address once the session has ended, calling signOut once", async () => {
    const s = await signedIn({ path: "/" });
    fireEvent.click(signOutButton());
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
    expect(s.signOut).toHaveBeenCalledTimes(1);
    expect(s.history.location.pathname).toBe("/");
    expect(returnTo()).toBe("/");
    expect(screen.queryByRole("banner")).toBeNull();
  });

  it("returns to the address signed out from", async () => {
    await signedIn({ path: "/no/such/page" });
    fireEvent.click(signOutButton());
    await screen.findByText(t("signIn.prompt"));
    expect(returnTo()).toBe("/no/such/page");
  });

  it("reads Signing out… and is disabled while it works", async () => {
    let finish: () => void = () => undefined;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    await signedIn({ signOut: () => pending });
    fireEvent.click(signOutButton());
    const button = await screen.findByRole<HTMLButtonElement>("button", {
      name: t("header.signingOut"),
    });
    expect(button.disabled).toBe(true);
    fireEvent.click(button);

    await act(async () => {
      finish();
      await pending;
    });
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
  });

  it("calls signOut once however often it is pressed", async () => {
    const s = await signedIn({
      signOut: () => new Promise<void>(() => undefined),
    });
    fireEvent.click(signOutButton());
    const button = await screen.findByRole("button", {
      name: t("header.signingOut"),
    });
    fireEvent.click(button);
    fireEvent.click(button);
    expect(s.signOut).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["Escape", () => fireEvent.keyDown(document.body, { key: "Escape" })],
    ["a pointer press outside", () => fireEvent.pointerDown(document.body)],
  ])(
    "calls signOut once when the menu is closed by %s and opened again while the call is out",
    async (_how, close) => {
      const s = await signedIn({
        signOut: () => new Promise<void>(() => undefined),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("button", { name: t("header.signingOut") });

      close();
      expect(accountButton().getAttribute("aria-expanded")).toBe("false");
      fireEvent.click(accountButton());

      const button = screen.getByRole<HTMLButtonElement>("button", {
        name: t("header.signingOut"),
      });
      expect(button.disabled).toBe(true);
      fireEvent.click(button);
      expect(s.signOut).toHaveBeenCalledTimes(1);
    },
  );

  describe("when it fails", () => {
    const failure = () => new ApiError("SERVICE_UNAVAILABLE", {}, TRACE_ID);

    it("raises an error toast with the message and the trace id", async () => {
      await signedIn({ signOut: () => Promise.reject(failure()) });
      fireEvent.click(signOutButton());
      const alert = await screen.findByRole("alert");
      expect(alert.textContent).toContain(t("errors.SERVICE_UNAVAILABLE"));
      expect(alert.textContent).toContain(TRACE_ID);
    });

    it("leaves the person signed in, with the button working again", async () => {
      await signedIn({ signOut: () => Promise.reject(failure()) });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      const button = screen.getByRole<HTMLButtonElement>("button", {
        name: t("header.signOut"),
      });
      expect(button.disabled).toBe(false);
      expect(screen.queryByText(t("signIn.prompt"))).toBeNull();
    });

    it("can be tried again", async () => {
      let fail = true;
      const s = await signedIn({
        signOut: () => (fail ? Promise.reject(failure()) : Promise.resolve()),
      });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      fail = false;
      fireEvent.click(signOutButton());
      expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
      expect(s.signOut).toHaveBeenCalledTimes(2);
    });

    it("copies the trace id with the copy button", async () => {
      const writeText = vi.fn(() => Promise.resolve());
      Object.defineProperty(navigator, "clipboard", {
        value: { writeText },
        configurable: true,
      });
      await signedIn({ signOut: () => Promise.reject(failure()) });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      fireEvent.click(screen.getByRole("button", { name: t("traceId.copy") }));
      await waitFor(() => {
        expect(writeText).toHaveBeenCalledWith(TRACE_ID);
      });
    });
  });
});

describe("the Next Game link", () => {
  const spoken = (count: number) => t("header.nextGame.spoken", { count });

  it("is not there when the list is empty", async () => {
    const s = setup({ path: "/" });
    await s.load();
    await s.waiting([]);
    expect(bannerLinks()).toEqual([]);
  });

  it.each([
    ["the lobby, ids in the order sent", "/", [9n, 4n, 5n], "9", 3],
    ["a game not waiting", "/games/12", [9n, 4n], "9", 2],
  ] as const)(
    "at %s with waiting games %j links to the first, with the count",
    async (_where, path, ids, first, count) => {
      const s = setup({ path });
      await s.load();
      await s.waiting(ids);

      const link = nextGame(count);
      expect(link).toBeTruthy();
      expect(link?.getAttribute("href")).toBe(`/games/${first}`);
      // The badge shows the count, 1 included.
      expect(within(link as HTMLElement).getByText(String(count))).toBeTruthy();
    },
  );

  it("leaves out the game whose room is on screen, and links to the first of the rest", async () => {
    const s = setup({ path: "/games/3" });
    await s.load();
    await s.waiting([3n, 4n, 5n]);
    const link = nextGame(2);
    expect(link?.getAttribute("href")).toBe("/games/4");
    expect(link?.getAttribute("aria-label")).toBe(spoken(2));
  });

  it("is not there when the only waiting game is the one on screen", async () => {
    const s = setup({ path: "/games/7" });
    await s.load();
    await s.waiting([7n]);
    expect(bannerLinks()).toEqual([]);
  });

  it("follows the user stream at the lobby with no reload", async () => {
    const s = setup({ path: "/" });
    await s.load();
    await s.waiting([3n], "a");
    expect(nextGame(1)?.getAttribute("href")).toBe("/games/3");

    await s.waiting([5n, 3n], "b");
    expect(nextGame(1)).toBeNull();
    expect(nextGame(2)?.getAttribute("href")).toBe("/games/5");

    await s.waiting([], "c");
    expect(bannerLinks()).toEqual([]);
  });

  it("follows the page as it moves between games", async () => {
    const s = setup({ path: "/games/7" });
    await s.load();
    await s.waiting([7n, 9n]);
    expect(nextGame(1)?.getAttribute("href")).toBe("/games/9");

    await act(async () => {
      s.history.push("/games/9");
      await settle();
    });
    expect(nextGame(1)?.getAttribute("href")).toBe("/games/7");
  });
});
