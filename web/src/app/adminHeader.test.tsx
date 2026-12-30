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
