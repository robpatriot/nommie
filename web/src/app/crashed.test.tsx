// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MESSAGES } from "../i18n/messages";
import type * as SettingsModule from "../settings/SettingsPage";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";
import type * as HeaderModule from "./Header";

/** Which part of the app throws while rendering, chosen by each test. */
const broken = vi.hoisted(() => ({ settings: false, header: false }));

const SECRET = "boom: the developer's own words 8f3a";

vi.mock("../settings/SettingsPage", async (importOriginal) => {
  const original = await importOriginal<typeof SettingsModule>();
  return {
    ...original,
    SettingsPage: () => {
      if (broken.settings) throw new Error(SECRET);
      return <original.SettingsPage />;
    },
  };
});

vi.mock("./Header", async (importOriginal) => {
  const original = await importOriginal<typeof HeaderModule>();
  return {
    ...original,
    Header: () => {
      if (broken.header) throw new Error(SECRET);
      return <original.Header />;
    },
  };
});

beforeEach(() => {
  broken.settings = false;
  broken.header = false;
  // React and the router report a caught error on the console.
  vi.spyOn(console, "error").mockImplementation(() => undefined);
  vi.spyOn(console, "warn").mockImplementation(() => undefined);
});

afterEach(() => {
  vi.restoreAllMocks();
});

function start(path: string, languages?: readonly string[]) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  return renderApp({ server, path, ...(languages && { languages }) });
}

async function settled() {
  await act(async () => {
    await settle();
  });
}

const card = () => screen.findByRole("heading", { name: t("crashed.title") });
const reloadButton = () =>
  screen.getByRole("button", { name: t("crashed.reload") });

/** The header is there, and its menus lead to `link`. */
function follow(menu: string, link: string) {
  // The lobby has a `header` of its own, so the app's is found by its menu.
  const opener = screen.getByRole("button", { name: menu });
  const element = opener.closest("header");
  if (!element) throw new Error(`the menu is not in a header: ${menu}`);
  const header = within(element);
  fireEvent.click(opener);
  // The breadcrumb, a nav, names the lobby too.
  const item = header
    .getAllByRole("link", { name: link })
    .find((each) => !each.closest("nav"));
  if (!item) throw new Error(`no link in the menu: ${link}`);
  fireEvent.click(item);
}

describe("a page that throws while rendering", () => {
  it("shows the card with the header kept, and never the error's text", async () => {
    broken.settings = true;
    start("/settings");

    expect(await card()).toBeTruthy();
    expect(screen.getByText(t("crashed.body"))).toBeTruthy();
    expect(reloadButton()).toBeTruthy();
    expect(screen.getByRole("banner")).toBeTruthy();
    expect(document.body.innerHTML).not.toContain(SECRET);
    expect(document.body.innerHTML).not.toContain("8f3a");
  });

  it("reloads only when the button is pressed, and then once", async () => {
    broken.settings = true;
    const { reload, clock, wake } = start("/settings");
    await card();

    await act(() => clock.advance(120_000));
    act(() => {
      wake.fire();
    });
    await settled();
    expect(reload).not.toHaveBeenCalled();

    fireEvent.click(reloadButton());
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("is left behind by moving to another page through the header", async () => {
    broken.settings = true;
    const { history, reload } = start("/settings");
    await card();

    follow(t("header.brand.menu"), t("header.brand.lobby"));
    expect(
      await screen.findByRole("heading", { name: t("lobby.hero.title") }),
    ).toBeTruthy();
    expect(history.location.pathname).toBe("/");
    expect(
      screen.queryByRole("heading", { name: t("crashed.title") }),
    ).toBeNull();
    expect(screen.queryByText(t("crashed.body"))).toBeNull();
    expect(reload).not.toHaveBeenCalled();
  });

  it("shows the card when it is moved to from a page that works", async () => {
    broken.settings = true;
    start("/");
    await screen.findByRole("heading", { name: t("lobby.hero.title") });

    follow(t("header.account.menu", { name: "Ada" }), t("header.settings"));
    expect(await card()).toBeTruthy();
    expect(screen.getByRole("banner")).toBeTruthy();
    expect(
      screen.queryByRole("heading", { name: t("lobby.hero.title") }),
    ).toBeNull();
  });

  it.each(["fr-FR", "de-DE", "es-ES", "it-IT"] as const)(
    "shows the card in the person's language, %s",
    async (locale) => {
      const there = createTranslator({ locale, messages: MESSAGES[locale] });
      broken.settings = true;
      const { reload } = start("/settings", [locale]);

      expect(
        await screen.findByRole("heading", { name: there("crashed.title") }),
      ).toBeTruthy();
      expect(there("crashed.title")).not.toBe(t("crashed.title"));
      expect(screen.getByText(there("crashed.body"))).toBeTruthy();
      fireEvent.click(
        screen.getByRole("button", { name: there("crashed.reload") }),
      );
      expect(reload).toHaveBeenCalledTimes(1);
    },
  );
});

describe("a header that throws while rendering", () => {
  it("leaves the card to take the whole screen", async () => {
    broken.header = true;
    const { reload } = start("/");

    expect(await card()).toBeTruthy();
    expect(screen.getByText(t("crashed.body"))).toBeTruthy();
    expect(screen.queryByRole("banner")).toBeNull();
    expect(screen.getAllByRole("heading")).toHaveLength(1);
    expect(screen.getAllByRole("button")).toHaveLength(1);
    expect(screen.queryByText(t("lobby.hero.title"))).toBeNull();
    expect(document.body.innerHTML).not.toContain("8f3a");
    expect(reload).not.toHaveBeenCalled();

    fireEvent.click(reloadButton());
    expect(reload).toHaveBeenCalledTimes(1);
  });
});
