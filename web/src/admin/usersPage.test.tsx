// @vitest-environment jsdom
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  type AdminUser,
  type SearchUsersRequest,
} from "../gen/nommie/v1/admin_pb";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { INDICATOR_DELAY_MS } from "../live/timings";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { anAdminUser } from "../test/admin";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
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

/** Holds a handler's answer until a test lets it go. */
function gate() {
  let release: () => void = () => undefined;
  const released = new Promise<void>((resolve) => {
    release = resolve;
  });
  return {
    released,
    release: () => {
      release();
    },
  };
}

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

const rowNames = () =>
  screen
    .queryAllByRole("heading", { level: 2 })
    .map((each) => each.textContent);
const showMore = () => screen.queryByRole("button", { name: "Show more" });
const loadingButton = () =>
  screen.queryByRole("button", { name: t("history.loadingMore") });
const row = (name: string) => screen.getByRole("article", { name });
const rowButton = (name: string, label: string) =>
  within(row(name)).getByRole<HTMLButtonElement>("button", { name: label });

describe("the two pages", () => {
  it("leads /admin to /admin/users", async () => {
    const s = setup(() => ({ users: [] }), "/admin");
    await s.load();
    await screen.findByRole("heading", { level: 1 });
    expect(s.history.location.pathname).toBe("/admin/users");
  });

  it.each([
    ["/admin/users", "users"],
    ["/admin/audit", "audit"],
  ] as const)(
    "has the navigation of both sections at %s, marking only its own",
    async (path, current) => {
      const s = setup(() => ({ users: [] }), path);
      await s.load();
      const nav = await screen.findByRole("navigation", {
        name: t("admin.sections.label"),
      });
      const users = within(nav).getByRole("link", {
        name: t("admin.sections.users"),
      });
      const audit = within(nav).getByRole("link", {
        name: t("admin.sections.audit"),
      });
      expect(users.getAttribute("href")).toBe("/admin/users");
      expect(audit.getAttribute("href")).toBe("/admin/audit");
      expect(users.getAttribute("aria-current")).toBe(
        current === "users" ? "page" : null,
      );
      expect(audit.getAttribute("aria-current")).toBe(
        current === "audit" ? "page" : null,
      );
    },
  );

  it.each([
    ["/admin/users", "admin.sections.users"],
    ["/admin/audit", "admin.sections.audit"],
  ] as const)("has the heading of level 1 for %s", async (path, key) => {
    const s = setup(() => ({ users: [] }), path);
    await s.load();
    const heading = await screen.findByRole("heading", { level: 1 });
    expect(heading.textContent).toBe(t(key));
  });

  it("shows the page not found page at an address under /admin that is neither", async () => {
    const s = setup(() => ({ users: [] }), "/admin/other");
    await s.load();
    expect(await screen.findByText(t("notFound.title"))).toBeTruthy();
    expect(
      screen.queryByRole("navigation", { name: t("admin.sections.label") }),
    ).toBeNull();
  });
});

describe("the list", () => {
  it("asks for twenty users with an empty query from the start when it opens, and shows the loading line until answered", async () => {
    const answer = gate();
    const s = setup(async () => {
      await answer.released;
      return { users: [KIM] };
    });
    await s.load();
    await s.flush();
    expect(s.requests().length).toBeGreaterThan(0);
    for (const request of s.requests()) {
      expect(request.query).toBe("");
      expect(request.pageSize).toBe(20);
      expect(request.pageToken).toBe("");
    }
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(screen.queryByRole("article")).toBeNull();

    answer.release();
    await s.flush();
    expect(screen.queryByText(t("loading"))).toBeNull();
    expect(row("Kim")).toBeTruthy();
  });

  it("shows a row for each user in the order sent, each an article named by a heading of level 2", async () => {
    const s = setup(() => ({ users: [KIM, ME, LEE] }));
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    expect(rowNames()).toEqual(["Kim", "Ada", "Lee"]);
    for (const name of ["Kim", "Ada", "Lee"]) {
      expect(
        within(row(name)).getByRole("heading", { level: 2, name }),
      ).toBeTruthy();
    }
  });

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

  it("shows no time element and no Joined for a user sent with no joining date", async () => {
    const s = setup(() => ({ users: [anAdminUser({ createdAtMs: null })] }));
    await s.load();
    const article = await screen.findByRole("article", { name: "Kim" });
    expect(article.querySelector("time")).toBeNull();
    const joined = t
      .markup("admin.users.joined", { date: "", time: (chunks) => chunks })
      .trim();
    expect(joined.length).toBeGreaterThan(0);
    expect(article.textContent).not.toContain(joined);
    expect(
      within(article).getByText(t("admin.users.id", { id: "2" })),
    ).toBeTruthy();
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

  it("is there exactly when the latest answer carried a token", async () => {
    const without = setup(() => ({ users: FIRST, nextPageToken: "" }));
    await without.load();
    await screen.findByRole("article", { name: "Kim" });
    expect(showMore()).toBeNull();
  });

  it("is there when the answer carries a token", async () => {
    const s = setup(() => ({ users: FIRST, nextPageToken: "p2" }));
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    expect(showMore()).toBeTruthy();
  });

  it("sends one request with twenty, the token and the query of the list, and until answered disables the button reading Loading…, keeps the rows and sends nothing on a second press", async () => {
    const answer = gate();
    const s = setup(async (request) => {
      if (request.pageToken === "") {
        return { users: FIRST, nextPageToken: "p2" };
      }
      await answer.released;
      return { users: [more(5n, "Mia")], nextPageToken: "" };
    });
    await s.load();
    await screen.findByRole("article", { name: "Kim" });

    fireEvent.click(showMore() as HTMLElement);
    await s.flush();
    const asked = s.requests().filter((request) => request.pageToken === "p2");
    expect(asked).toHaveLength(1);
    expect(asked[0]?.pageSize).toBe(20);
    expect(asked[0]?.query).toBe("");
    const button = screen.getByRole<HTMLButtonElement>("button", {
      name: t("history.loadingMore"),
    });
    expect(button.disabled).toBe(true);
    expect(rowNames()).toEqual(["Kim", "Lee"]);

    fireEvent.click(button);
    await s.flush();
    expect(
      s.requests().filter((request) => request.pageToken === "p2"),
    ).toHaveLength(1);

    answer.release();
    await s.flush();
    expect(rowNames()).toEqual(["Kim", "Lee", "Mia"]);
  });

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
  });

  it("adds each page's users after those listed, in the order sent, and follows the latest token", async () => {
    const s = setup((request) => {
      switch (request.pageToken) {
        case "":
          return { users: FIRST, nextPageToken: "p2" };
        case "p2":
          return {
            users: [more(5n, "Eve"), more(4n, "Dan")],
            nextPageToken: "p3",
          };
        default:
          return { users: [more(6n, "Fay")], nextPageToken: "" };
      }
    });
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    fireEvent.click(showMore() as HTMLElement);
    await s.flush();
    expect(rowNames()).toEqual(["Kim", "Lee", "Eve", "Dan"]);
    expect(showMore()).toBeTruthy();
    fireEvent.click(showMore() as HTMLElement);
    await s.flush();
    expect(rowNames()).toEqual(["Kim", "Lee", "Eve", "Dan", "Fay"]);
    expect(showMore()).toBeNull();
    expect(s.requests().at(-1)?.pageToken).toBe("p3");
  });

  it("moves the focus to the first user added when the button goes", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { users: FIRST, nextPageToken: "p2" }
        : { users: [more(5n, "Eve"), more(4n, "Dan")] },
    );
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const button = showMore() as HTMLElement;
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(showMore()).toBeNull();
    expect(document.activeElement).toBe(row("Eve"));
  });

  it("moves the focus to the last user listed when the button goes after an answer with none", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { users: FIRST, nextPageToken: "p2" }
        : { users: [] },
    );
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const button = showMore() as HTMLElement;
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(showMore()).toBeNull();
    expect(document.activeElement).toBe(row("Lee"));
  });

  it("keeps the focus on the button when it stays", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { users: FIRST, nextPageToken: "p2" }
        : { users: [more(5n, "Eve")], nextPageToken: "p3" },
    );
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const button = showMore() as HTMLElement;
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(rowNames()).toEqual(["Kim", "Lee", "Eve"]);
    expect(document.activeElement).toBe(showMore());
  });

  it.each([
    ["goes", ""],
    ["stays", "p3"],
  ])(
    "leaves the focus where the person moved it while the request was out, when the button %s",
    async (_what, next) => {
      const answer = gate();
      const s = setup(async (request) => {
        if (request.pageToken === "") {
          return { users: FIRST, nextPageToken: "p2" };
        }
        await answer.released;
        return { users: [more(5n, "Eve")], nextPageToken: next };
      });
      await s.load();
      await screen.findByRole("article", { name: "Kim" });
      const button = showMore() as HTMLElement;
      button.focus();
      fireEvent.click(button);
      await s.flush();
      const crumb = within(
        screen.getByRole("navigation", { name: t("header.trail.label") }),
      ).getByRole("link", { name: t("header.brand.lobby") });
      crumb.focus();
      answer.release();
      await s.flush();
      expect(rowNames()).toEqual(["Kim", "Lee", "Eve"]);
      expect(document.activeElement).toBe(crumb);
    },
  );
});

describe.each(["the first page", "a Show more"] as const)(
  "when the request for %s fails",
  (which) => {
    const TOKEN = which === "the first page" ? "" : "p2";
    const SHOWN = which === "the first page" ? "Kim" : "Mia";

    function open() {
      const state: { failure: ConnectError | null } = { failure: null };
      const s = setup((request) => {
        if (request.pageToken === TOKEN && state.failure) throw state.failure;
        if (request.pageToken === "") {
          return {
            users: [KIM],
            nextPageToken: which === "the first page" ? "" : "p2",
          };
        }
        return { users: [anAdminUser({ id: 5n, displayName: "Mia" })] };
      });
      return {
        ...s,
        fail(error: ConnectError | null) {
          state.failure = error;
        },
        attempts: () =>
          s.requests().filter((request) => request.pageToken === TOKEN),
        async start(error: ConnectError, signedOut = false) {
          if (which === "the first page") {
            state.failure = error;
            // The session ends before the user's stream is open.
            if (!signedOut) await s.load();
            await s.flush();
            return;
          }
          await s.load();
          await screen.findByRole("article", { name: "Kim" });
          state.failure = error;
          fireEvent.click(showMore() as HTMLElement);
          await s.flush();
        },
      };
    }

    const loadingState = () => {
      if (which === "the first page") {
        expect(screen.getByText(t("loading"))).toBeTruthy();
      } else {
        expect(
          screen.getByRole<HTMLButtonElement>("button", {
            name: t("history.loadingMore"),
          }).disabled,
        ).toBe(true);
        expect(rowNames()).toEqual(["Kim"]);
      }
    };

    it("is sent again with the same arguments, whatever the error, until it is answered", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INVALID_CURSOR));
      const first = s.attempts().length;
      expect(first).toBeGreaterThan(0);
      await s.advance(5_000);
      expect(s.attempts().length).toBeGreaterThan(first);
      for (const request of s.attempts()) {
        expect(request.pageSize).toBe(20);
        expect(request.pageToken).toBe(TOKEN);
        expect(request.query).toBe("");
      }
      s.fail(null);
      await s.advance(10_000);
      expect(row(SHOWN)).toBeTruthy();
      expect(screen.queryByText(t("loading"))).toBeNull();
      expect(loadingButton()).toBeNull();
    });

    it("keeps its loading state while retried, with no toast and no error", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
      await s.advance(5_000);
      loadingState();
      expect(screen.queryByRole("alert")).toBeNull();
      expect(screen.queryByRole("button", { name: /try again/i })).toBeNull();
    });

    it("shows the reconnecting indicator after the indicator's delay and clears it when answered", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
      expect(screen.queryByRole("status")).toBeNull();
      await s.advance(INDICATOR_DELAY_MS - 1);
      expect(screen.queryByRole("status")).toBeNull();
      await s.advance(1);
      expect(screen.getByRole("status").textContent).toContain(
        t("connection.reconnecting"),
      );
      s.fail(null);
      await s.advance(10_000);
      expect(row(SHOWN)).toBeTruthy();
      expect(screen.queryByRole("status")).toBeNull();
    });

    it("is stopped by leaving the page: nothing more is sent and the indicator clears", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
      await s.advance(INDICATOR_DELAY_MS);
      expect(screen.getByRole("status")).toBeTruthy();
      act(() => {
        s.history.push("/settings");
      });
      await s.flush();
      const sent = s.requests().length;
      await s.advance(20_000);
      expect(s.requests()).toHaveLength(sent);
      expect(screen.queryByRole("status")).toBeNull();
    });

    it("is not sent again after UNAUTHENTICATED, and the person sees sign-in", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.UNAUTHENTICATED), true);
      expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
      const sent = s.requests().length;
      await s.advance(20_000);
      expect(s.requests()).toHaveLength(sent);
    });
  },
);
