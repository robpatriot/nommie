// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import type { ConnectError } from "@connectrpc/connect";
import { act, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  DeployReportSchema,
  DeployStarter,
  type DeployReport,
} from "../gen/nommie/v1/admin_pb";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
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
    readonly exitCode?: number;
    readonly version?: string;
    readonly status?: readonly { name: string; value: string }[];
  } = {},
): DeployReport {
  return create(DeployReportSchema, {
    finishedAt: timestampFromMs(FINISHED),
    startedBy: DeployStarter.MANUAL,
    exitCode: fields.exitCode ?? 0,
    tag: "abc1234",
    version: fields.version ?? "v1.2",
    status: fields.status
      ? fields.status.map((line) => ({ ...line }))
      : [{ name: "environment", value: "local" }],
  });
}

type Answer = { report?: DeployReport };

function setup(handler: () => Answer | Promise<Answer>) {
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
      getDeployReport: () => Promise.resolve(handler()),
      searchUsers: () => ({ users: [] }),
      listAuditLog: () => ({ entries: [] }),
    },
  });
  const app = renderApp({ server, path: "/admin/deploys" });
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
});

describe("a report whose exit code is not 0", () => {
  it("says the last deploy failed, with its exit code", async () => {
    const s = setup(() => ({
      report: aReport({ exitCode: 143, version: "v1.2" }),
    }));
    await s.load();
    expect(
      await headlineOf(
        t("admin.deploys.failed", { what: "v1.2", code: "143" }),
      ),
    ).toBeTruthy();
    expect(
      screen.queryByText(t("admin.deploys.succeeded", { what: "v1.2" })),
    ).toBeNull();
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

describe("asking for the report when the call fails", () => {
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
});
