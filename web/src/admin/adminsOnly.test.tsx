// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { anAdminUser } from "../test/admin";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, someSettings } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

function setup(path: string, admin: boolean) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ id: 1n, displayName: "Ada", admin }) }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: {
      searchUsers: () => ({
        users: [
          anAdminUser({ id: 1n, displayName: "Ada", admin: true }),
          anAdminUser({ id: 2n, displayName: "Kim" }),
        ],
      }),
      listAuditLog: () => ({ entries: [] }),
    },
  });
  const app = renderApp({ server, path });
  return {
    ...app,
    server,
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
    },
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
    async advance(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    adminCalls: () =>
      server.received.filter((call) =>
        call.procedure.startsWith("nommie.v1.AdminService/"),
      ),
  };
}

const title = () =>
  screen.queryByRole("heading", { level: 1, name: t("admin.only.title") });
const sections = () =>
  screen.queryByRole("navigation", { name: t("admin.sections.label") });

describe("the page for someone who is not an admin", () => {
  it.each(["/admin/users", "/admin/audit"])(
    "shows the joke, the plain line and the link to the lobby at %s, with no tabs",
    async (path) => {
      const s = setup(path, false);
      await s.load();
      expect(await screen.findByRole("heading", { level: 1 })).toBeTruthy();
      expect(title()).toBeTruthy();
      expect(screen.getByText(t("admin.only.body"))).toBeTruthy();
      expect(
        screen
          .getByRole("link", { name: t("notFound.lobby") })
          .getAttribute("href"),
      ).toBe("/");
      expect(sections()).toBeNull();
    },
  );

  it.each(["/admin/users", "/admin/audit"])(
    "sends no request to AdminService at %s, however far the clock is advanced",
    async (path) => {
      const s = setup(path, false);
      await s.load();
      expect(title()).toBeTruthy();
      await s.advance(60_000);
      expect(s.adminCalls()).toEqual([]);
    },
  );

  it.each(["/admin/users", "/admin/audit"])(
    "hides its picture from assistive technology at %s",
    async (path) => {
      const s = setup(path, false);
      await s.load();
      expect(title()).toBeTruthy();
      expect(screen.queryAllByRole("img")).toEqual([]);
    },
  );
});

describe("a change of role while on an admin page", () => {
  it("replaces the users with the page for an ordinary user, closes an open confirm dialog, and sends nothing more", async () => {
    const s = setup("/admin/users", true);
    await s.load();
    const row = await screen.findByRole("article", { name: "Kim" });
    fireEvent.click(
      within(row).getByRole("button", { name: t("admin.grant.button") }),
    );
    expect(screen.getByRole("dialog")).toBeTruthy();

    await s.account(false);
    expect(title()).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.queryByRole("article")).toBeNull();
    expect(sections()).toBeNull();

    const sent = s.adminCalls().length;
    await s.advance(120_000);
    expect(s.adminCalls()).toHaveLength(sent);
  });

  it("sends no search that was waiting on its delay when the role is lost", async () => {
    const s = setup("/admin/users", true);
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    fireEvent.change(
      screen.getByRole("searchbox", { name: t("admin.users.search") }),
      { target: { value: "kim" } },
    );
    await s.advance(100);
    await s.account(false);
    expect(title()).toBeTruthy();

    const sent = s.adminCalls().length;
    await s.advance(120_000);
    expect(s.adminCalls()).toHaveLength(sent);
  });

  it("replaces the page for an ordinary user with the users' page when they become an admin", async () => {
    const s = setup("/admin/users", false);
    await s.load();
    expect(title()).toBeTruthy();

    await s.account(true);
    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: t("admin.sections.users"),
      }),
    ).toBeTruthy();
    expect(title()).toBeNull();
    expect(sections()).toBeTruthy();
    expect(await screen.findByRole("article", { name: "Kim" })).toBeTruthy();
  });
});
