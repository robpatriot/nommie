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
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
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

type Setup = ReturnType<typeof setup>;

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
const before = (a: Node, b: Node) =>
  Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

describe("the header", () => {
  describe("at every address", () => {
    it.each([
      ["the lobby", "/"],
      ["a game", "/games/7"],
      ["an address no route has", "/no/such/page"],
      ["a game the room does not accept", "/games/abc"],
    ])("shows at %s", async (_where, path) => {
      const s = setup({ path });
      await s.load();
      expect(banner()).toBeTruthy();
      expect(brandButton()).toBeTruthy();
      expect(accountButton()).toBeTruthy();
    });

    it("holds the brand's button, the trail, the Next Game link and the account button, in that order", async () => {
      const s = setup({ path: "/games/7" });
      await s.load();
      await s.waiting([9n]);

      const next = nextGame(1);
      const nav = trail();
      expect(next).toBeTruthy();
      expect(nav).toBeTruthy();
      expect(before(brandButton(), nav as Node)).toBe(true);
      expect(before(nav as Node, next as Node)).toBe(true);
      expect(before(next as Node, accountButton())).toBe(true);
    });

    it("has no trail and no Next Game link when there is none", async () => {
      const s = setup({ path: "/" });
      await s.load();
      expect(trail()).toBeNull();
      expect(bannerLinks()).toEqual([]);
      expect(brandButton()).toBeTruthy();
      expect(accountButton()).toBeTruthy();
    });

    it("is not shown to someone signed out", async () => {
      const server = createFakeServer({
        user: {
          getMe: () => {
            throw serverError(ErrorCode.UNAUTHENTICATED);
          },
        },
      });
      renderApp({ server });
      await screen.findByText(t("signIn.prompt"));
      expect(
        screen.queryByRole("button", { name: t("header.brand.menu") }),
      ).toBeNull();
    });
  });

  describe("the brand's menu", () => {
    it("has the name Nommie navigation menu, and is closed at first", async () => {
      const s = setup();
      await s.load();
      expect(brandButton().getAttribute("aria-expanded")).toBe("false");
      expect(
        within(banner()).queryByRole("link", { name: t("header.brand.lobby") }),
      ).toBeNull();
    });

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

    it.each([["/no/such/page"], ["/games/7"]])(
      "does not mark the Lobby link as the current page at %s",
      async (path) => {
        const s = setup({ path });
        await s.load();
        fireEvent.click(brandButton());
        const menu = brandButton().parentElement as HTMLElement;
        expect(
          within(menu)
            .getByRole("link", { name: t("header.brand.lobby") })
            .getAttribute("aria-current"),
        ).toBeNull();
      },
    );

    it("goes to the lobby by the Lobby link", async () => {
      const s = setup({ path: "/no/such/page" });
      await s.load();
      fireEvent.click(brandButton());
      fireEvent.click(
        within(banner()).getByRole("link", { name: t("header.brand.lobby") }),
      );
      await s.waiting([]);
      expect(s.history.location.pathname).toBe("/");
      expect(
        await screen.findByRole("heading", { name: t("lobby.hero.title") }),
      ).toBeTruthy();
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

    it("writes the id as plain digits", async () => {
      const s = setup({ path: "/games/1234567" });
      await s.load();
      expect(
        within(trail() as HTMLElement).getByText(
          t("header.trail.game", { id: "1234567" }),
        ),
      ).toBeTruthy();
    });

    it("shows for the largest id the room accepts", async () => {
      const s = setup({ path: "/games/9223372036854775807" });
      await s.load();
      expect(
        within(trail() as HTMLElement).getByText(
          t("header.trail.game", { id: "9223372036854775807" }),
        ),
      ).toBeTruthy();
    });

    it("goes to the lobby by its link", async () => {
      const s = setup({ path: "/games/7" });
      await s.load();
      fireEvent.click(
        within(trail() as HTMLElement).getByRole("link", {
          name: t("header.brand.lobby"),
        }),
      );
      await s.waiting([]);
      expect(s.history.location.pathname).toBe("/");
    });

    it("reads Lobby / Settings at /settings, with Lobby a link to / and Settings the current page", async () => {
      const s = setup({ path: "/settings" });
      await s.load();
      const nav = trail() as HTMLElement;
      expect(nav).toBeTruthy();
      expect(
        within(nav)
          .getByRole("link", { name: t("header.brand.lobby") })
          .getAttribute("href"),
      ).toBe("/");
      const here = within(nav).getByText(t("header.settings"));
      expect(here.getAttribute("aria-current")).toBe("page");
      expect(within(nav).getAllByRole("link")).toHaveLength(1);
    });

    it("goes to the lobby by its link at /settings", async () => {
      const s = setup({ path: "/settings" });
      await s.load();
      fireEvent.click(
        within(trail() as HTMLElement).getByRole("link", {
          name: t("header.brand.lobby"),
        }),
      );
      await s.waiting([]);
      expect(s.history.location.pathname).toBe("/");
    });

    it.each([
      ["the lobby", "/"],
      ["an address no route has", "/no/such/page"],
      ["a game id of letters", "/games/abc"],
      ["a game id of zero", "/games/0"],
      ["a negative game id", "/games/-3"],
      ["a game id above the largest", "/games/9223372036854775808"],
      ["a game id with a sign", "/games/+7"],
    ])("is not there at %s", async (_where, path) => {
      const s = setup({ path });
      await s.load();
      expect(trail()).toBeNull();
    });
  });

  describe("the account menu", () => {
    it.each([
      ["Ada Lovelace", "AL"],
      ["Grace", "GR"],
      ["grace brewster hopper", "GB"],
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

    it("holds one link, Settings, to /settings, above Sign out", async () => {
      const s = setup();
      await s.load();
      fireEvent.click(accountButton());
      const panel = accountButton().nextElementSibling as HTMLElement;
      const links = within(panel).getAllByRole("link");
      expect(links).toHaveLength(1);
      const settings = links[0] as HTMLElement;
      expect(settings.textContent).toBe(t("header.settings"));
      expect(settings.getAttribute("href")).toBe("/settings");
      expect(
        before(
          settings,
          within(panel).getByRole("button", { name: t("header.signOut") }),
        ),
      ).toBe(true);
    });

    it("goes to /settings by the Settings link, and closes", async () => {
      const s = setup({ path: "/" });
      await s.load();
      fireEvent.click(accountButton());
      fireEvent.click(
        within(banner()).getByRole("link", { name: t("header.settings") }),
      );
      await act(async () => {
        await settle();
      });
      expect(s.history.location.pathname).toBe("/settings");
      expect(accountButton().getAttribute("aria-expanded")).toBe("false");
      expect(
        await screen.findByRole("heading", {
          level: 1,
          name: t("settings.title"),
        }),
      ).toBeTruthy();
    });

    it("holds nothing while closed", async () => {
      const s = setup();
      await s.load();
      expect(screen.queryByText(t("header.account.signedInAs"))).toBeNull();
      expect(
        screen.queryByRole("button", { name: t("header.signOut") }),
      ).toBeNull();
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

    it("keeps the toast until it is dismissed", async () => {
      await signedIn({ signOut: () => Promise.reject(failure()) });
      fireEvent.click(signOutButton());
      await screen.findByRole("alert");
      await act(async () => {
        await Promise.resolve();
      });
      expect(screen.getByRole("alert")).toBeTruthy();
      fireEvent.click(screen.getByRole("button", { name: t("toast.dismiss") }));
      expect(screen.queryByRole("alert")).toBeNull();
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

  it("is not there before the user stream's first list", async () => {
    const s = setup({ path: "/" });
    await s.load();
    expect(bannerLinks()).toEqual([]);
  });

  it("is not there when the list is empty", async () => {
    const s = setup({ path: "/" });
    await s.load();
    await s.waiting([]);
    expect(bannerLinks()).toEqual([]);
  });

  it.each([
    ["the lobby", "/", [4n, 9n], "4", 2],
    ["the lobby", "/", [9n], "9", 1],
    ["the lobby, ids in the order sent", "/", [9n, 4n, 5n], "9", 3],
    ["a game not waiting", "/games/12", [9n, 4n], "9", 2],
    ["an address no route has", "/no/such/page", [6n], "6", 1],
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

  it.each([
    ["/games/4", "3"],
    ["/games/3", "4"],
    ["/games/5", "3"],
  ])(
    "leaves out the game whose room is on screen (%s), and links to the first of the rest, %s",
    async (path, first) => {
      const s = setup({ path });
      await s.load();
      await s.waiting([3n, 4n, 5n]);
      const link = nextGame(2);
      expect(link?.getAttribute("href")).toBe(`/games/${first}`);
      expect(link?.getAttribute("aria-label")).toBe(spoken(2));
    },
  );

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

  it("follows the user stream in a game's room with no reload", async () => {
    const s = setup({ path: "/games/7" });
    await s.load();
    await s.waiting([9n], "a");
    expect(nextGame(1)?.getAttribute("href")).toBe("/games/9");

    await s.waiting([7n, 9n, 11n], "b");
    expect(nextGame(2)?.getAttribute("href")).toBe("/games/9");

    await s.waiting([7n], "c");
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

  it("goes to the game it names", async () => {
    const s: Setup = setup({ path: "/" });
    await s.load();
    await s.waiting([9n]);
    fireEvent.click(nextGame(1) as HTMLElement);
    await act(async () => {
      await settle();
    });
    expect(s.history.location.pathname).toBe("/games/9");
  });
});
