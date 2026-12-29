// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  type AdminUser,
  type SearchUsersRequest,
} from "../gen/nommie/v1/admin_pb";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { anAdminUser } from "../test/admin";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const ME = anAdminUser({ id: 1n, displayName: "Ada", admin: true });
const KIM = anAdminUser({ id: 2n, displayName: "Kim" });
const LEE = anAdminUser({
  id: 3n,
  displayName: "Lee",
  admin: true,
  email: "lee@example.test",
});

interface Page {
  readonly users: AdminUser[];
  readonly nextPageToken?: string;
}
type Handler = (request: SearchUsersRequest) => Page | Promise<Page>;

function setup(handler: Handler, path = "/admin/users") {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({
        user: aUser({ id: 1n, displayName: "Ada", admin: true }),
      }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: {
      searchUsers: (request) => Promise.resolve(handler(request)),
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
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [], token: "w" },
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
    async flush() {
      await act(async () => {
        await settle();
      });
    },
    requests: () =>
      server.received
        .filter((call) => call.procedure.endsWith("/SearchUsers"))
        .map((call) => call.message as SearchUsersRequest),
  };
}

const showMore = () => screen.queryByRole("button", { name: "Show more" });
const row = (name: string) => screen.getByRole("article", { name });
const rowButton = (name: string, label: string) =>
  within(row(name)).getByRole<HTMLButtonElement>("button", { name: label });

it("leads /admin to /admin/users", async () => {
  const s = setup(() => ({ users: [] }), "/admin");
  await s.load();
  await screen.findByRole("heading", { level: 1 });
  expect(s.history.location.pathname).toBe("/admin/users");
});

describe("the list", () => {
  it("shows the email, the id and the joining date in a time element", async () => {
    const created = Date.UTC(2026, 2, 14, 9, 0);
    const s = setup(() => ({ users: [KIM] }));
    await s.load();
    const article = await screen.findByRole("article", { name: "Kim" });
    expect(within(article).getByText("kim@example.test")).toBeTruthy();
    expect(
      within(article).getByText(t("admin.users.id", { id: "2" })),
    ).toBeTruthy();
    const time = article.querySelector("time");
    expect(time?.getAttribute("datetime")).toBe(
      new Date(created).toISOString(),
    );
    const date = new Intl.DateTimeFormat("en-GB", {
      dateStyle: "medium",
    }).format(new Date(created));
    expect(time?.textContent).toBe(date);
    expect(article.textContent).toContain(
      t.markup("admin.users.joined", { date, time: (chunks) => chunks }),
    );
  });

  it("marks an admin Admin and the signed-in user you, and no one else", async () => {
    const s = setup(() => ({ users: [ME, KIM, LEE] }));
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const admin = t("admin.users.admin");
    const you = t("table.you");
    expect(within(row("Ada")).getByText(admin)).toBeTruthy();
    expect(within(row("Ada")).getByText(you)).toBeTruthy();
    expect(within(row("Lee")).getByText(admin)).toBeTruthy();
    expect(within(row("Lee")).queryByText(you)).toBeNull();
    expect(within(row("Kim")).queryByText(admin)).toBeNull();
    expect(within(row("Kim")).queryByText(you)).toBeNull();
  });

  it("has Grant admin on an ordinary user's row, Revoke admin on an admin's, and disables the signed-in user's own", async () => {
    const s = setup(() => ({ users: [ME, KIM, LEE] }));
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const grant = t("admin.grant.button");
    const revoke = t("admin.revoke.button");
    expect(rowButton("Kim", grant).disabled).toBe(false);
    expect(
      within(row("Kim")).queryByRole("button", { name: revoke }),
    ).toBeNull();
    expect(rowButton("Lee", revoke).disabled).toBe(false);
    expect(
      within(row("Lee")).queryByRole("button", { name: grant }),
    ).toBeNull();
    expect(rowButton("Ada", revoke).disabled).toBe(true);
  });
});

describe("Show more", () => {
  const FIRST = [KIM, LEE];
  const more = (id: bigint, name: string) =>
    anAdminUser({ id, displayName: name });

  it("carries the query of the list on screen", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { users: FIRST, nextPageToken: "p2" }
        : { users: [more(5n, "Mia")] },
    );
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    fireEvent.change(
      screen.getByRole("searchbox", { name: t("admin.users.search") }),
      { target: { value: "example" } },
    );
    await s.advance(300);
    await s.flush();
    fireEvent.click(showMore() as HTMLElement);
    await s.flush();
    const asked = s.requests().filter((request) => request.pageToken === "p2");
    expect(asked.length).toBeGreaterThan(0);
    for (const request of asked) {
      expect(request.query).toBe("example");
    }
    expect(row("Mia")).toBeTruthy();
  });
});
