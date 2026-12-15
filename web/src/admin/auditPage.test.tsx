// @vitest-environment jsdom
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  AuditAction,
  type AuditEntry,
  type ListAuditLogRequest,
} from "../gen/nommie/v1/admin_pb";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { Phase } from "../gen/nommie/v1/game_pb";
import { INDICATOR_DELAY_MS } from "../live/timings";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { anAuditEntry } from "../test/admin";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const ADA = aUser({ id: 1n, displayName: "Ada", admin: true });
const KIM = aUser({ id: 2n, displayName: "Kim", admin: true });

interface Page {
  readonly entries: AuditEntry[];
  readonly nextPageToken?: string;
}
type Handler = (request: ListAuditLogRequest) => Page | Promise<Page>;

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

function setup(handler: Handler, path = "/admin/audit") {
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
      listAuditLog: (request) => Promise.resolve(handler(request)),
      searchUsers: () => ({ users: [] }),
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
        .filter((call) => call.procedure.endsWith("/ListAuditLog"))
        .map((call) => call.message as ListAuditLogRequest),
  };
}

const entry = (id: bigint, fields: Parameters<typeof anAuditEntry>[0] = {}) =>
  anAuditEntry({ id, ...fields });
const items = () => screen.queryAllByRole("listitem");
const sentences = () =>
  items().map((item) => item.querySelector("p")?.textContent);
const showMore = () => screen.queryByRole("button", { name: "Show more" });
const loadingButton = () =>
  screen.queryByRole("button", { name: t("history.loadingMore") });
const inOrder = (a: Node, b: Node) =>
  Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

describe("the log", () => {
  it("asks for twenty entries from the start when it opens, and shows the loading line until answered", async () => {
    const answer = gate();
    const s = setup(async () => {
      await answer.released;
      return { entries: [entry(1n)] };
    });
    await s.load();
    await s.flush();
    expect(s.requests().length).toBeGreaterThan(0);
    for (const request of s.requests()) {
      expect(request.pageSize).toBe(20);
      expect(request.pageToken).toBe("");
    }
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(items()).toEqual([]);

    answer.release();
    await s.flush();
    expect(screen.queryByText(t("loading"))).toBeNull();
    expect(items()).toHaveLength(1);
  });

  it("shows a sentence for each entry, in the order sent", async () => {
    const s = setup(() => ({
      entries: [
        entry(5n, { action: AuditAction.GRANT_ADMIN, actor: ADA, target: KIM }),
        entry(4n, {
          action: AuditAction.REVOKE_ADMIN,
          actor: ADA,
          target: KIM,
        }),
        entry(3n, {
          action: AuditAction.DELETE_GAME,
          actor: ADA,
          target: null,
          gameId: 7n,
          gameName: "Friday",
          gamePhase: Phase.PLAYING,
        }),
        entry(2n, {
          action: AuditAction.BOOTSTRAP_ADMIN,
          actor: null,
          target: KIM,
        }),
        entry(1n, { action: AuditAction.UNSPECIFIED }),
      ],
    }));
    await s.load();
    await screen.findAllByRole("listitem");
    expect(sentences()).toEqual([
      t("admin.audit.granted", { actor: "Ada", target: "Kim" }),
      t("admin.audit.revoked", { actor: "Ada", target: "Kim" }),
      t("admin.audit.deleted", { actor: "Ada", game: "Friday" }),
      t("admin.audit.bootstrapped", { target: "Kim" }),
      t("admin.audit.unknown"),
    ]);
  });

  it.each([
    [
      "a grant sent without a target",
      { action: AuditAction.GRANT_ADMIN, target: null },
    ],
    [
      "a revoke sent without an actor",
      { action: AuditAction.REVOKE_ADMIN, actor: null },
    ],
    [
      "a deletion with an empty game name",
      { action: AuditAction.DELETE_GAME, target: null, gameName: "" },
    ],
    [
      "a bootstrap sent without a target",
      { action: AuditAction.BOOTSTRAP_ADMIN, actor: null, target: null },
    ],
  ] as const)("shows the unknown sentence for %s", async (_what, fields) => {
    const s = setup(() => ({ entries: [entry(1n, fields)] }));
    await s.load();
    await screen.findAllByRole("listitem");
    expect(sentences()).toEqual([t("admin.audit.unknown")]);
  });

  it("shows when the change was made in a time element, after the sentence", async () => {
    const at = Date.UTC(2026, 5, 1, 18, 30);
    const s = setup(() => ({ entries: [entry(1n, { atMs: at })] }));
    await s.load();
    const [item] = await screen.findAllByRole("listitem");
    const time = (item as HTMLElement).querySelector("time");
    expect(time?.getAttribute("datetime")).toBe(new Date(at).toISOString());
    expect(time?.textContent).toBe(
      new Intl.DateTimeFormat("en-GB", {
        dateStyle: "medium",
        timeStyle: "short",
      }).format(new Date(at)),
    );
    const sentence = within(item as HTMLElement).getByText(
      t("admin.audit.granted", { actor: "Ada", target: "Kim" }),
    );
    expect(inOrder(sentence, time as Node)).toBe(true);
  });

  it("shows no time element for an entry sent with no instant", async () => {
    const s = setup(() => ({ entries: [entry(1n, { atMs: null })] }));
    await s.load();
    const [item] = await screen.findAllByRole("listitem");
    expect((item as HTMLElement).querySelector("time")).toBeNull();
  });

  it("names each person the entry was sent with by name and id, the actor first, after the sentence", async () => {
    const s = setup(() => ({
      entries: [entry(1n, { actor: ADA, target: KIM })],
    }));
    await s.load();
    const [item] = await screen.findAllByRole("listitem");
    const within_ = within(item as HTMLElement);
    const actor = within_.getByText(
      t("admin.audit.person", { name: "Ada", id: "1" }),
    );
    const target = within_.getByText(
      t("admin.audit.person", { name: "Kim", id: "2" }),
    );
    expect(inOrder(actor, target)).toBe(true);
    const sentence = within_.getByText(
      t("admin.audit.granted", { actor: "Ada", target: "Kim" }),
    );
    expect(inOrder(sentence, actor)).toBe(true);
  });

  it("names only the people it was sent with", async () => {
    const s = setup(() => ({
      entries: [
        entry(1n, {
          action: AuditAction.BOOTSTRAP_ADMIN,
          actor: null,
          target: KIM,
        }),
      ],
    }));
    await s.load();
    const [item] = await screen.findAllByRole("listitem");
    expect(
      within(item as HTMLElement).getByText(
        t("admin.audit.person", { name: "Kim", id: "2" }),
      ),
    ).toBeTruthy();
    expect(
      within(item as HTMLElement).queryByText(
        t("admin.audit.person", { name: "Ada", id: "1" }),
      ),
    ).toBeNull();
  });

  it.each([
    [Phase.PREGAME, "admin.audit.phase.notStarted"],
    [Phase.BIDDING, "admin.audit.phase.inProgress"],
    [Phase.TRUMP_SELECTION, "admin.audit.phase.inProgress"],
    [Phase.PLAYING, "admin.audit.phase.inProgress"],
    [Phase.FINISHED, "admin.audit.phase.finished"],
    [Phase.ABANDONED, "admin.audit.phase.abandoned"],
  ] as const)(
    "adds the game's id and its state for a deletion in phase %s",
    async (gamePhase, key) => {
      const s = setup(() => ({
        entries: [
          entry(1n, {
            action: AuditAction.DELETE_GAME,
            actor: ADA,
            target: null,
            gameId: 12n,
            gameName: "Friday",
            gamePhase,
          }),
        ],
      }));
      await s.load();
      const [item] = await screen.findAllByRole("listitem");
      const facts = within(item as HTMLElement);
      expect(facts.getByText(t("lobby.card.game", { id: "12" }))).toBeTruthy();
      expect(facts.getByText(t(key))).toBeTruthy();
      const person = facts.getByText(
        t("admin.audit.person", { name: "Ada", id: "1" }),
      );
      expect(
        inOrder(person, facts.getByText(t("lobby.card.game", { id: "12" }))),
      ).toBe(true);
    },
  );

  it("adds the game but no state for a deletion in a phase it has no words for", async () => {
    const s = setup(() => ({
      entries: [
        entry(1n, {
          action: AuditAction.DELETE_GAME,
          target: null,
          gameId: 12n,
          gameName: "Friday",
          gamePhase: Phase.UNSPECIFIED,
        }),
      ],
    }));
    await s.load();
    const [item] = await screen.findAllByRole("listitem");
    expect(
      within(item as HTMLElement).getByText(t("lobby.card.game", { id: "12" })),
    ).toBeTruthy();
    for (const key of [
      "notStarted",
      "inProgress",
      "finished",
      "abandoned",
    ] as const) {
      expect(
        within(item as HTMLElement).queryByText(t(`admin.audit.phase.${key}`)),
      ).toBeNull();
    }
  });

  it("adds no game to an entry that is not a deletion", async () => {
    const s = setup(() => ({
      entries: [entry(1n, { gameId: 12n, gamePhase: Phase.FINISHED })],
    }));
    await s.load();
    const [item] = await screen.findAllByRole("listitem");
    expect(
      within(item as HTMLElement).queryByText(
        t("lobby.card.game", { id: "12" }),
      ),
    ).toBeNull();
    expect(
      within(item as HTMLElement).queryByText(t("admin.audit.phase.finished")),
    ).toBeNull();
  });

  it("says nothing has been recorded when answered with no entries", async () => {
    const s = setup(() => ({ entries: [] }));
    await s.load();
    expect(await screen.findByText(t("admin.audit.empty"))).toBeTruthy();
    expect(items()).toEqual([]);
    expect(showMore()).toBeNull();
  });

  it("has no search box", async () => {
    const s = setup(() => ({ entries: [entry(1n)] }));
    await s.load();
    await screen.findAllByRole("listitem");
    expect(screen.queryByRole("searchbox")).toBeNull();
  });

  it("asks again, with the loading line, each time it is left for Users and come back to", async () => {
    const second = gate();
    // Held in an object: the handler reads it as the test changes it.
    const state = { hold: false };
    const s = setup(async () => {
      if (state.hold) await second.released;
      return { entries: [entry(1n)] };
    });
    await s.load();
    await screen.findAllByRole("listitem");
    state.hold = true;
    const before = s.requests().length;

    fireEvent.click(
      screen.getByRole("link", { name: t("admin.sections.users") }),
    );
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/users");
    fireEvent.click(
      screen.getByRole("link", { name: t("admin.sections.audit") }),
    );
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/audit");
    expect(s.requests().length).toBeGreaterThan(before);
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(items()).toEqual([]);

    second.release();
    await s.flush();
    expect(screen.queryByText(t("loading"))).toBeNull();
    expect(items()).toHaveLength(1);
  });
});

describe("Show more", () => {
  const FIRST = [entry(3n), entry(2n)];
  const named = (id: bigint, name: string) =>
    entry(id, { actor: aUser({ id, displayName: name }), target: KIM });
  /** The actor named in each item's sentence. */
  const actors = () =>
    items().map((item) => item.querySelector("p")?.textContent.split(" ")[0]);

  it("is there exactly when the latest answer carried a token", async () => {
    const without = setup(() => ({ entries: FIRST, nextPageToken: "" }));
    await without.load();
    await screen.findAllByRole("listitem");
    expect(showMore()).toBeNull();
  });

  it("is there when the answer carries a token", async () => {
    const s = setup(() => ({ entries: FIRST, nextPageToken: "p2" }));
    await s.load();
    await screen.findAllByRole("listitem");
    expect(showMore()).toBeTruthy();
  });

  it("sends one request with twenty and the token, and until answered disables the button reading Loading…, keeps the items and sends nothing on a second press", async () => {
    const answer = gate();
    const s = setup(async (request) => {
      if (request.pageToken === "") {
        return {
          entries: [named(3n, "Cy"), named(2n, "Di")],
          nextPageToken: "p2",
        };
      }
      await answer.released;
      return { entries: [named(1n, "Ed")] };
    });
    await s.load();
    await screen.findAllByRole("listitem");

    fireEvent.click(showMore() as HTMLElement);
    await s.flush();
    const asked = s.requests().filter((request) => request.pageToken === "p2");
    expect(asked).toHaveLength(1);
    expect(asked[0]?.pageSize).toBe(20);
    const button = screen.getByRole<HTMLButtonElement>("button", {
      name: t("history.loadingMore"),
    });
    expect(button.disabled).toBe(true);
    expect(actors()).toEqual(["Cy", "Di"]);

    fireEvent.click(button);
    await s.flush();
    expect(
      s.requests().filter((request) => request.pageToken === "p2"),
    ).toHaveLength(1);

    answer.release();
    await s.flush();
    expect(actors()).toEqual(["Cy", "Di", "Ed"]);
  });

  it("adds each page's entries after those listed, in the order sent, and follows the latest token", async () => {
    const s = setup((request) => {
      switch (request.pageToken) {
        case "":
          return { entries: [named(6n, "Cy")], nextPageToken: "p2" };
        case "p2":
          return {
            entries: [named(5n, "Eve"), named(4n, "Dan")],
            nextPageToken: "p3",
          };
        default:
          return { entries: [named(3n, "Fay")] };
      }
    });
    await s.load();
    await screen.findAllByRole("listitem");
    fireEvent.click(showMore() as HTMLElement);
    await s.flush();
    expect(actors()).toEqual(["Cy", "Eve", "Dan"]);
    expect(showMore()).toBeTruthy();
    fireEvent.click(showMore() as HTMLElement);
    await s.flush();
    expect(actors()).toEqual(["Cy", "Eve", "Dan", "Fay"]);
    expect(showMore()).toBeNull();
    expect(s.requests().at(-1)?.pageToken).toBe("p3");
  });

  it("moves the focus to the first item added when the button goes", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { entries: [named(6n, "Cy")], nextPageToken: "p2" }
        : { entries: [named(5n, "Eve"), named(4n, "Dan")] },
    );
    await s.load();
    await screen.findAllByRole("listitem");
    const button = showMore() as HTMLElement;
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(showMore()).toBeNull();
    expect(document.activeElement).toBe(items()[1]);
  });

  it("moves the focus to the last item listed when the button goes after an answer with none", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { entries: FIRST, nextPageToken: "p2" }
        : { entries: [] },
    );
    await s.load();
    await screen.findAllByRole("listitem");
    const button = showMore() as HTMLElement;
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(showMore()).toBeNull();
    expect(document.activeElement).toBe(items()[1]);
  });

  it("keeps the focus on the button when it stays", async () => {
    const s = setup((request) =>
      request.pageToken === ""
        ? { entries: FIRST, nextPageToken: "p2" }
        : { entries: [named(5n, "Eve")], nextPageToken: "p3" },
    );
    await s.load();
    await screen.findAllByRole("listitem");
    const button = showMore() as HTMLElement;
    button.focus();
    fireEvent.click(button);
    await s.flush();
    expect(items()).toHaveLength(3);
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
          return { entries: FIRST, nextPageToken: "p2" };
        }
        await answer.released;
        return { entries: [named(5n, "Eve")], nextPageToken: next };
      });
      await s.load();
      await screen.findAllByRole("listitem");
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
      expect(items()).toHaveLength(3);
      expect(document.activeElement).toBe(crumb);
    },
  );
});

describe.each(["the first page", "a Show more"] as const)(
  "when the request for %s fails",
  (which) => {
    const TOKEN = which === "the first page" ? "" : "p2";

    function open() {
      const state: { failure: ConnectError | null } = { failure: null };
      const s = setup((request) => {
        if (request.pageToken === TOKEN && state.failure) throw state.failure;
        if (request.pageToken === "") {
          return {
            entries: [entry(2n)],
            nextPageToken: which === "the first page" ? "" : "p2",
          };
        }
        return { entries: [entry(1n)] };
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
          await screen.findAllByRole("listitem");
          state.failure = error;
          fireEvent.click(showMore() as HTMLElement);
          await s.flush();
        },
      };
    }

    const expected = which === "the first page" ? 1 : 2;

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
      }
      s.fail(null);
      await s.advance(10_000);
      expect(items()).toHaveLength(expected);
      expect(screen.queryByText(t("loading"))).toBeNull();
      expect(loadingButton()).toBeNull();
    });

    it("keeps its loading state while retried, with no toast and no error", async () => {
      const s = open();
      await s.start(serverError(ErrorCode.INTERNAL));
      await s.advance(5_000);
      if (which === "the first page") {
        expect(screen.getByText(t("loading"))).toBeTruthy();
      } else {
        expect(loadingButton()?.hasAttribute("disabled")).toBe(true);
        expect(items()).toHaveLength(1);
      }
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
      expect(items()).toHaveLength(expected);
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
