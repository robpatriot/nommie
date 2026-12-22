// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import type { ConnectError } from "@connectrpc/connect";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  DeployReportSchema,
  DeployStarter,
  type DeployReport,
} from "../gen/nommie/v1/admin_pb";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { LOCALES } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const FINISHED = Date.UTC(2026, 11, 20, 14, 5);

function aReport(
  fields: {
    readonly startedBy?: DeployStarter;
    readonly exitCode?: number;
    readonly tag?: string;
    readonly version?: string;
    readonly atMs?: number | null;
    readonly status?: readonly { name: string; value: string }[];
  } = {},
): DeployReport {
  const atMs = fields.atMs === undefined ? FINISHED : fields.atMs;
  return create(DeployReportSchema, {
    ...(atMs === null ? {} : { finishedAt: timestampFromMs(atMs) }),
    startedBy: fields.startedBy ?? DeployStarter.MANUAL,
    exitCode: fields.exitCode ?? 0,
    tag: fields.tag ?? "abc1234",
    version: fields.version ?? "v1.2",
    status: fields.status
      ? fields.status.map((line) => ({ ...line }))
      : [{ name: "environment", value: "local" }],
  });
}

type Answer = { report?: DeployReport };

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

function setup(
  handler: () => Answer | Promise<Answer>,
  options: { admin?: boolean; path?: string } = {},
) {
  const admin = options.admin ?? true;
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ id: 1n, displayName: "Ada", admin }) }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: {
      getDeployReport: () => Promise.resolve(handler()),
      searchUsers: () => ({ users: [] }),
      listAuditLog: () => ({ entries: [] }),
    },
  });
  const app = renderApp({ server, path: options.path ?? "/admin/deploys" });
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
      server.received.filter((call) =>
        call.procedure.endsWith("/GetDeployReport"),
      ),
    adminCalls: () =>
      server.received.filter((call) =>
        call.procedure.startsWith("nommie.v1.AdminService/"),
      ),
  };
}

const text = (element: Element | null) => element?.textContent ?? "";
const inOrder = (a: Node, b: Node) =>
  Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
const headlineOf = (message: string) => screen.findByText(message);
const entries = (container: HTMLElement) =>
  [...container.querySelectorAll("dt")].map((dt) => [
    text(dt),
    text(dt.parentElement?.querySelector("dd") ?? dt.nextElementSibling),
  ]);

describe("the Deploys tab", () => {
  it("is the third tab, after Audit log, leading to /admin/deploys", async () => {
    const s = setup(() => ({ report: aReport() }));
    await s.load();
    const nav = await screen.findByRole("navigation", {
      name: t("admin.sections.label"),
    });
    const links = within(nav).getAllByRole("link");
    expect(links.map((link) => text(link))).toEqual([
      t("admin.sections.users"),
      t("admin.sections.audit"),
      t("admin.sections.deploys"),
    ]);
    expect(links[2]?.getAttribute("href")).toBe("/admin/deploys");
  });

  it("is reached by clicking it from another tab", async () => {
    const s = setup(() => ({ report: aReport() }), { path: "/admin/users" });
    await s.load();
    fireEvent.click(
      await screen.findByRole("link", { name: t("admin.sections.deploys") }),
    );
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/deploys");
    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: t("admin.sections.deploys"),
      }),
    ).toBeTruthy();
  });

  it("shows Admin in the header's breadcrumb", async () => {
    const s = setup(() => ({ report: aReport() }));
    await s.load();
    await screen.findByRole("heading", { level: 1 });
    const trail = screen.getByRole("navigation", {
      name: t("header.trail.label"),
    });
    const here = trail.querySelector("[aria-current='page']");
    expect(text(here)).toBe(t("header.brand.admin"));
  });
});

describe("the page for someone who is not an admin", () => {
  it("shows the admins-only page with no tabs and asks the server for nothing", async () => {
    const s = setup(() => ({ report: aReport() }), { admin: false });
    await s.load();
    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: t("admin.only.title"),
      }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("navigation", { name: t("admin.sections.label") }),
    ).toBeNull();
    await s.advance(60_000);
    expect(s.adminCalls()).toEqual([]);
  });
});

describe("a report whose exit code is 0", () => {
  it("says the last deploy succeeded, naming the version", async () => {
    const s = setup(() => ({ report: aReport({ version: "v1.2" }) }));
    await s.load();
    expect(
      await headlineOf(t("admin.deploys.succeeded", { what: "v1.2" })),
    ).toBeTruthy();
    expect(screen.queryByText(/abc1234/)).toBeNull();
    expect(
      screen.queryByText(t("admin.deploys.failed", { what: "v1.2", code: 0 })),
    ).toBeNull();
  });

  it.each(["none", "unknown"])(
    "names the tag when the version is %s",
    async (version) => {
      const s = setup(() => ({ report: aReport({ version, tag: "abc1234" }) }));
      await s.load();
      expect(
        await headlineOf(t("admin.deploys.succeeded", { what: "abc1234" })),
      ).toBeTruthy();
      expect(screen.queryByText(new RegExp(version))).toBeNull();
    },
  );

  it("says it was started by a person for a manual deploy", async () => {
    const s = setup(() => ({
      report: aReport({ startedBy: DeployStarter.MANUAL }),
    }));
    await s.load();
    await screen.findByText(t("admin.deploys.succeeded", { what: "v1.2" }));
    expect(
      screen.getByText(new RegExp(t("admin.deploys.manual"))),
    ).toBeTruthy();
    expect(screen.queryByText(t("admin.deploys.automatic"))).toBeNull();
  });

  it("says it was started automatically for an automatic deploy", async () => {
    const s = setup(() => ({
      report: aReport({ startedBy: DeployStarter.AUTOMATIC }),
    }));
    await s.load();
    await screen.findByText(t("admin.deploys.succeeded", { what: "v1.2" }));
    expect(
      screen.getByText(new RegExp(t("admin.deploys.automatic"))),
    ).toBeTruthy();
    expect(screen.queryByText(t("admin.deploys.manual"))).toBeNull();
  });

  it("shows when it finished in a time element, formatted as the audit log's times are", async () => {
    const s = setup(() => ({ report: aReport({ atMs: FINISHED }) }));
    await s.load();
    await screen.findByText(t("admin.deploys.succeeded", { what: "v1.2" }));
    const time = document.querySelector("time");
    expect(time?.getAttribute("datetime")).toBe(
      new Date(FINISHED).toISOString(),
    );
    expect(time?.textContent).toBe(
      new Intl.DateTimeFormat("en-GB", {
        dateStyle: "medium",
        timeStyle: "short",
      }).format(new Date(FINISHED)),
    );
  });

  it("shows no time element for a report sent with no finish time", async () => {
    const s = setup(() => ({ report: aReport({ atMs: null }) }));
    await s.load();
    await screen.findByText(t("admin.deploys.succeeded", { what: "v1.2" }));
    expect(document.querySelector("time")).toBeNull();
  });
});

describe("a report whose exit code is not 0", () => {
  it.each([1, 143])(
    "says the last deploy failed, with exit code %s",
    async (code) => {
      const s = setup(() => ({
        report: aReport({ exitCode: code, version: "v1.2" }),
      }));
      await s.load();
      expect(
        await headlineOf(
          t("admin.deploys.failed", { what: "v1.2", code: String(code) }),
        ),
      ).toBeTruthy();
      expect(
        screen.queryByText(t("admin.deploys.succeeded", { what: "v1.2" })),
      ).toBeNull();
    },
  );

  it("names the tag when the version is none", async () => {
    const s = setup(() => ({
      report: aReport({ exitCode: 2, version: "none", tag: "def5678" }),
    }));
    await s.load();
    expect(
      await headlineOf(
        t("admin.deploys.failed", { what: "def5678", code: "2" }),
      ),
    ).toBeTruthy();
  });
});

describe("under the headline", () => {
  const status = [
    { name: "environment", value: "local" },
    { name: "highest", value: "v1.3: newer" },
    { name: "held", value: "" },
    { name: "environment", value: "again" },
    { name: "zeta", value: "last" },
  ];

  it("shows the note, then every status entry, name and value, in order as sent", async () => {
    const s = setup(() => ({ report: aReport({ status }) }));
    await s.load();
    const headline = await screen.findByText(
      t("admin.deploys.succeeded", { what: "v1.2" }),
    );
    const note = screen.getByText(t("admin.deploys.note"));
    expect(inOrder(headline, note)).toBe(true);
    const list = document.querySelector("dl") as HTMLElement;
    expect(inOrder(note, list)).toBe(true);
    expect(entries(list)).toEqual(status.map((l) => [l.name, l.value]));
  });

  it("shows the note and no entries for a report with no status", async () => {
    const s = setup(() => ({ report: aReport({ status: [] }) }));
    await s.load();
    await screen.findByText(t("admin.deploys.succeeded", { what: "v1.2" }));
    expect(screen.getByText(t("admin.deploys.note"))).toBeTruthy();
    expect(document.querySelectorAll("dt")).toHaveLength(0);
  });
});

describe("with no report", () => {
  it("says no deploy has reported yet, with no headline or entries", async () => {
    const s = setup(() => ({}));
    await s.load();
    expect(await screen.findByText(t("admin.deploys.none"))).toBeTruthy();
    expect(screen.queryByText(t("admin.deploys.note"))).toBeNull();
    expect(document.querySelectorAll("dt")).toHaveLength(0);
  });
});

describe("asking for the report", () => {
  it("asks when the page opens and shows the loading line until answered", async () => {
    const answer = gate();
    const s = setup(async () => {
      await answer.released;
      return { report: aReport() };
    });
    await s.load();
    await s.flush();
    expect(s.requests().length).toBeGreaterThan(0);
    expect(screen.getByText(t("loading"))).toBeTruthy();
    expect(screen.queryByText(t("admin.deploys.none"))).toBeNull();

    answer.release();
    await s.flush();
    expect(screen.queryByText(t("loading"))).toBeNull();
    expect(
      screen.getByText(t("admin.deploys.succeeded", { what: "v1.2" })),
    ).toBeTruthy();
  });

  it("asks again, and shows the newer report, each time it is left for another tab and come back to", async () => {
    const state = { report: aReport({ version: "v1.2" }) };
    const s = setup(() => ({ report: state.report }));
    await s.load();
    await screen.findByText(t("admin.deploys.succeeded", { what: "v1.2" }));
    const before = s.requests().length;
    state.report = aReport({ version: "v1.3", exitCode: 1 });

    fireEvent.click(
      screen.getByRole("link", { name: t("admin.sections.users") }),
    );
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/users");
    fireEvent.click(
      screen.getByRole("link", { name: t("admin.sections.deploys") }),
    );
    await s.flush();
    expect(s.history.location.pathname).toBe("/admin/deploys");
    expect(s.requests().length).toBeGreaterThan(before);
    expect(
      screen.getByText(t("admin.deploys.failed", { what: "v1.3", code: "1" })),
    ).toBeTruthy();
  });

  describe("when the call fails", () => {
    function open() {
      const state: { failure: ConnectError | null } = {
        failure: serverError(ErrorCode.INTERNAL),
      };
      const s = setup(() => {
        if (state.failure) throw state.failure;
        return { report: aReport() };
      });
      return {
        ...s,
        fail(error: ConnectError | null) {
          state.failure = error;
        },
      };
    }

    it("is asked again, whatever the error, until it is answered", async () => {
      const s = open();
      await s.load();
      await s.flush();
      const first = s.requests().length;
      expect(first).toBeGreaterThan(0);
      await s.advance(5_000);
      expect(s.requests().length).toBeGreaterThan(first);
      expect(screen.getByText(t("loading"))).toBeTruthy();
      expect(screen.queryByRole("alert")).toBeNull();

      s.fail(null);
      await s.advance(10_000);
      expect(screen.queryByText(t("loading"))).toBeNull();
      expect(
        screen.getByText(t("admin.deploys.succeeded", { what: "v1.2" })),
      ).toBeTruthy();
    });

    it("is not asked again once the page is left", async () => {
      const s = open();
      await s.load();
      await s.advance(5_000);
      act(() => {
        s.history.push("/settings");
      });
      await s.flush();
      const sent = s.requests().length;
      await s.advance(20_000);
      expect(s.requests()).toHaveLength(sent);
    });
  });
});

describe("the messages", () => {
  const keys = [
    "admin.sections.deploys",
    "admin.deploys.none",
    "admin.deploys.succeeded",
    "admin.deploys.failed",
    "admin.deploys.manual",
    "admin.deploys.automatic",
    "admin.deploys.finished",
    "admin.deploys.note",
  ];
  const lookup = (tree: unknown, key: string): unknown =>
    key
      .split(".")
      .reduce<unknown>(
        (node, part) => (node as Record<string, unknown> | undefined)?.[part],
        tree,
      );

  it.each(LOCALES)("%s has each message the page uses, not empty", (locale) => {
    for (const key of keys) {
      const message = lookup(MESSAGES[locale], key);
      expect(typeof message, key).toBe("string");
      expect((message as string).length, key).toBeGreaterThan(0);
    }
  });
});
