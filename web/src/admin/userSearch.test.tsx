// @vitest-environment jsdom
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  type AdminUser,
  type SearchUsersRequest,
} from "../gen/nommie/v1/admin_pb";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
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

const user = (id: bigint, name: string) =>
  anAdminUser({ id, displayName: name, email: `${name}@example.test` });

interface Page {
  readonly users: AdminUser[];
  readonly nextPageToken?: string;
}
type Handler = (request: SearchUsersRequest) => Page | Promise<Page>;

/** A handler's answer held until a test lets it go. */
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

function setup(handler: Handler) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({
        user: aUser({ id: 1n, displayName: "Ada", admin: true }),
      }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: { searchUsers: (request) => Promise.resolve(handler(request)) },
  });
  const app = renderApp({ server, path: "/admin/users" });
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
    /** Sets the box's text, as typing or pasting does. */
    type(value: string) {
      fireEvent.change(box(), { target: { value } });
    },
    requests: () =>
      server.received
        .filter((call) => call.procedure.endsWith("/SearchUsers"))
        .map((call) => call.message as SearchUsersRequest),
  };
}

const box = () =>
  screen.getByRole<HTMLInputElement>("searchbox", {
    name: t("admin.users.search"),
  });
const rowNames = () =>
  screen
    .queryAllByRole("heading", { level: 2 })
    .map((each) => each.textContent);
const queries = (s: { requests: () => SearchUsersRequest[] }) =>
  s.requests().map((request) => request.query);

/** A server with a list for "" and none for any other query. */
const base: Handler = (request) =>
  request.query === ""
    ? { users: [user(2n, "Kim"), user(3n, "Lee")] }
    : { users: [user(9n, request.query)] };

describe("the search box", () => {
  it("is there from the start, before any answer, named and limited to 100 characters", async () => {
    const answer = gate();
    const s = setup(async () => {
      await answer.released;
      return { users: [] };
    });
    await s.load();
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(box().getAttribute("maxlength")).toBe("100");
    answer.release();
    await s.flush();
  });
});

describe("sending a search", () => {
  it("sends it 300 ms after the last change with the text, twenty and an empty token", async () => {
    const s = setup(base);
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const before = s.requests().length;

    s.type("ki");
    await s.advance(299);
    expect(s.requests()).toHaveLength(before);
    await s.advance(1);
    const sent = s.requests().slice(before);
    expect(sent).toHaveLength(1);
    expect(sent[0]?.query).toBe("ki");
    expect(sent[0]?.pageSize).toBe(20);
    expect(sent[0]?.pageToken).toBe("");
  });

  it("sends one request with the last text for changes less than 300 ms apart", async () => {
    const s = setup(base);
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const before = s.requests().length;

    s.type("a");
    await s.advance(200);
    s.type("ab");
    await s.advance(200);
    s.type("abc");
    await s.advance(299);
    expect(s.requests()).toHaveLength(before);
    await s.advance(1);
    expect(queries(s).slice(before)).toEqual(["abc"]);
  });

  it.each([
    ["a tab inside the text", "a\tb", "a b"],
    ["another control character", "a\u0007b", "a b"],
    ["spaces at its ends", "  kim  ", "kim"],
    ["a control character at its end", "kim\t", "kim"],
    ["a control character at its start", "\tkim", "kim"],
  ])("sends %s tidied", async (_what, text, sent) => {
    const s = setup(base);
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const before = s.requests().length;
    s.type(text);
    await s.advance(300);
    expect(queries(s).slice(before)).toEqual([sent]);
  });

  it("sends nothing when the tidied text is that of the latest request", async () => {
    const s = setup(base);
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    const before = s.requests().length;

    // The first list was asked for with the empty query.
    s.type("   ");
    await s.advance(300);
    s.type("\t");
    await s.advance(300);
    expect(s.requests()).toHaveLength(before);

    s.type("kim");
    await s.advance(300);
    expect(queries(s).slice(before)).toEqual(["kim"]);
    s.type(" kim ");
    await s.advance(300);
    s.type("kim\t");
    await s.advance(300);
    expect(queries(s).slice(before)).toEqual(["kim"]);
  });

  it("keeps the rows listed until the request is sent, then shows the loading line until it is answered", async () => {
    const answer = gate();
    const s = setup(async (request) => {
      if (request.query === "") return base(request);
      await answer.released;
      return { users: [user(9n, "Zed")] };
    });
    await s.load();
    await screen.findByRole("article", { name: "Kim" });

    s.type("z");
    await s.advance(299);
    expect(rowNames()).toEqual(["Kim", "Lee"]);
    expect(screen.queryByText(t("loading"))).toBeNull();

    await s.advance(1);
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(screen.queryByRole("article")).toBeNull();

    answer.release();
    await s.flush();
    expect(screen.queryByText(t("loading"))).toBeNull();
    expect(rowNames()).toEqual(["Zed"]);
  });

  it("replaces the list with the answer, and clearing the box sends the empty query again", async () => {
    const s = setup(base);
    await s.load();
    await screen.findByRole("article", { name: "Kim" });

    s.type("zed");
    await s.advance(300);
    await s.flush();
    expect(rowNames()).toEqual(["zed"]);

    const before = s.requests().length;
    s.type("");
    await s.advance(299);
    expect(s.requests()).toHaveLength(before);
    await s.advance(1);
    await s.flush();
    expect(queries(s).slice(before)).toEqual([""]);
    expect(s.requests().at(-1)?.pageSize).toBe(20);
    expect(s.requests().at(-1)?.pageToken).toBe("");
    expect(rowNames()).toEqual(["Kim", "Lee"]);
  });

  it("shows No users match your search when answered with none", async () => {
    const s = setup((request) =>
      request.query === "" ? base(request) : { users: [] },
    );
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    s.type("nobody");
    await s.advance(300);
    await s.flush();
    expect(screen.getByText(t("admin.users.noMatches"))).toBeTruthy();
    expect(screen.queryByRole("article")).toBeNull();
  });

  it("never puts the search in the address", async () => {
    const s = setup(base);
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    s.type("kim@example.test");
    await s.advance(300);
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/users");
    expect(s.history.location.search).toBe("");
    expect(s.history.location.href).not.toContain("kim");
  });
});

describe("a late answer", () => {
  it("to an earlier search changes nothing once a later search was sent", async () => {
    const early = gate();
    const late = gate();
    const s = setup(async (request) => {
      if (request.query === "a") {
        await early.released;
        return { users: [user(8n, "Early")] };
      }
      if (request.query === "ab") {
        await late.released;
        return { users: [user(9n, "Later")] };
      }
      return base(request);
    });
    await s.load();
    await screen.findByRole("article", { name: "Kim" });

    s.type("a");
    await s.advance(300);
    s.type("ab");
    await s.advance(300);

    late.release();
    await s.flush();
    expect(rowNames()).toEqual(["Later"]);
    early.release();
    await s.flush();
    expect(rowNames()).toEqual(["Later"]);
    expect(screen.queryByText(t("loading"))).toBeNull();
  });

  it("is not sent again when the earlier request was being retried", async () => {
    const state: { failing: ConnectError | null } = {
      failing: serverError(ErrorCode.INTERNAL),
    };
    const s = setup((request) => {
      if (request.query === "a" && state.failing) throw state.failing;
      return base(request);
    });
    await s.load();
    await screen.findByRole("article", { name: "Kim" });

    s.type("a");
    await s.advance(300);
    await s.advance(5_000);
    expect(queries(s)).toContain("a");

    s.type("b");
    await s.advance(300);
    await s.flush();
    expect(rowNames()).toEqual(["b"]);

    const sent = s.requests().length;
    await s.advance(60_000);
    expect(s.requests()).toHaveLength(sent);
    expect(rowNames()).toEqual(["b"]);
  });

  it("of a Show more sent before a search adds nothing to the new list", async () => {
    const more = gate();
    const s = setup(async (request) => {
      if (request.pageToken === "p2") {
        await more.released;
        return { users: [user(5n, "Old")] };
      }
      if (request.query === "") {
        return { users: [user(2n, "Kim")], nextPageToken: "p2" };
      }
      return { users: [user(9n, "Fresh")] };
    });
    await s.load();
    await screen.findByRole("article", { name: "Kim" });
    fireEvent.click(screen.getByRole("button", { name: "Show more" }));
    await s.flush();

    s.type("fresh");
    await s.advance(300);
    await s.flush();
    expect(rowNames()).toEqual(["Fresh"]);

    more.release();
    await s.flush();
    expect(rowNames()).toEqual(["Fresh"]);
    expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();
  });
});

describe("a search that fails", () => {
  it("is sent again with the same arguments until answered, showing the loading line, with no toast", async () => {
    const state: { failing: ConnectError | null } = {
      failing: serverError(ErrorCode.INTERNAL),
    };
    const s = setup((request) => {
      if (request.query === "kim" && state.failing) throw state.failing;
      return base(request);
    });
    await s.load();
    await screen.findByRole("article", { name: "Kim" });

    s.type("kim");
    await s.advance(300);
    const first = s.requests().filter((request) => request.query === "kim");
    expect(first.length).toBeGreaterThan(0);
    await s.advance(5_000);
    const again = s.requests().filter((request) => request.query === "kim");
    expect(again.length).toBeGreaterThan(first.length);
    for (const request of again) {
      expect(request.pageSize).toBe(20);
      expect(request.pageToken).toBe("");
    }
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();

    state.failing = null;
    await s.advance(10_000);
    expect(rowNames()).toEqual(["kim"]);
  });
});
