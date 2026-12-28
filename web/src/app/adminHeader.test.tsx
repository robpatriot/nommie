// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, someSettings } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

function setup(path: string, admin: boolean) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ admin }) }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: { searchUsers: () => ({ users: [] }), listAuditLog: () => ({}) },
  });
  const app = renderApp({ server, path });
  return {
    ...app,
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
    },
    /** The user stream's account message, making the person an admin or not. */
    async account(isAdmin: boolean) {
      await act(async () => {
        users.send({
          message: {
            case: "account",
            value: {
              user: { id: 1n, displayName: "Ada", admin: isAdmin },
              settings: someSettings(),
            },
          },
        });
        await settle();
      });
    },
  };
}

const banner = () => {
  const first = screen.getAllByRole("banner")[0];
  if (!first) throw new Error("no header");
  return first;
};
const brandButton = () =>
  within(banner()).getByRole<HTMLButtonElement>("button", {
    name: t("header.brand.menu"),
  });
const adminLink = () =>
  within(banner()).queryByRole("link", { name: t("header.brand.admin") });
const lobbyLink = () =>
  within(banner()).getByRole("link", { name: t("header.brand.lobby") });

describe("the brand's menu link to Admin", () => {
  it("is after Lobby for an admin", async () => {
    const s = setup("/", true);
    await s.load();
    fireEvent.click(brandButton());
    const link = adminLink();
    expect(link).toBeTruthy();
    expect(
      lobbyLink().compareDocumentPosition(link as Node) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("is not there for anyone else", async () => {
    const s = setup("/", false);
    await s.load();
    fireEvent.click(brandButton());
    expect(lobbyLink()).toBeTruthy();
    expect(adminLink()).toBeNull();
  });

  it("leads to /admin/users and closes the menu", async () => {
    const s = setup("/", true);
    await s.load();
    fireEvent.click(brandButton());
    const link = adminLink() as HTMLElement;
    fireEvent.click(link);
    await act(async () => {
      await settle();
    });
    expect(s.history.location.pathname).toBe("/admin/users");
    expect(brandButton().getAttribute("aria-expanded")).toBe("false");
    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: t("admin.sections.users"),
      }),
    ).toBeTruthy();
  });

  it.each(["/admin/users", "/admin/audit"])(
    "is the current page at %s",
    async (path) => {
      const s = setup(path, true);
      await s.load();
      fireEvent.click(brandButton());
      expect(adminLink()?.getAttribute("aria-current")).toBe("page");
    },
  );
});

describe("the brand's menu items", () => {
  const menuLinks = () =>
    within(brandButton().nextElementSibling as HTMLElement).getAllByRole(
      "link",
    );

  it("are Lobby, Guide, History and Stats, in that order, for anyone else", async () => {
    const s = setup("/", false);
    await s.load();
    fireEvent.click(brandButton());
    expect(menuLinks().map((link) => link.textContent)).toEqual([
      t("header.brand.lobby"),
      t("header.brand.guide"),
      t("header.history"),
      t("header.stats"),
    ]);
  });

  it("are Lobby, Guide, History, Stats and Admin, in that order, for an admin", async () => {
    const s = setup("/", true);
    await s.load();
    fireEvent.click(brandButton());
    expect(menuLinks().map((link) => link.textContent)).toEqual([
      t("header.brand.lobby"),
      t("header.brand.guide"),
      t("header.history"),
      t("header.stats"),
      t("header.brand.admin"),
    ]);
  });

  it("have History linking to /history", async () => {
    const s = setup("/", false);
    await s.load();
    fireEvent.click(brandButton());
    expect(
      within(banner())
        .getByRole("link", { name: t("header.history") })
        .getAttribute("href"),
    ).toBe("/history");
  });

  it("mark History as the current page at /history, and not at the lobby", async () => {
    const at = setup("/history", false);
    await at.load();
    fireEvent.click(brandButton());
    const link = within(
      brandButton().nextElementSibling as HTMLElement,
    ).getByRole("link", { name: t("header.history") });
    expect(link.getAttribute("aria-current")).toBe("page");
  });

  it("leave History unmarked at the lobby", async () => {
    const s = setup("/", false);
    await s.load();
    fireEvent.click(brandButton());
    const link = within(
      brandButton().nextElementSibling as HTMLElement,
    ).getByRole("link", { name: t("header.history") });
    expect(link.getAttribute("aria-current")).toBeNull();
  });
});

describe("the header's trail", () => {
  it.each(["/admin/users", "/admin/audit"])(
    "reads Lobby / Admin at %s, Lobby linking to /",
    async (path) => {
      const s = setup(path, true);
      await s.load();
      const trail = screen.getByRole("navigation", {
        name: t("header.trail.label"),
      });
      expect(
        within(trail)
          .getByRole("link", { name: t("header.brand.lobby") })
          .getAttribute("href"),
      ).toBe("/");
      expect(within(trail).getByText(t("header.brand.admin"))).toBeTruthy();
    },
  );
});

describe("the user stream's account message", () => {
  it("brings the link when the person becomes an admin, and takes it away when they stop being one, with no reload", async () => {
    const s = setup("/", false);
    await s.load();
    fireEvent.click(brandButton());
    expect(adminLink()).toBeNull();

    await s.account(true);
    expect(adminLink()).toBeTruthy();

    await s.account(false);
    expect(adminLink()).toBeNull();
    expect(lobbyLink()).toBeTruthy();
  });
});
