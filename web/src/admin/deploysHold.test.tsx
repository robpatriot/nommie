// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { act, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  DeployReportSchema,
  DeployStarter,
  type DeployReport,
} from "../gen/nommie/v1/admin_pb";
import { MESSAGES } from "../i18n/messages";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const FINISHED = Date.UTC(2026, 11, 20, 14, 5);
const HELD = Date.UTC(2026, 11, 23, 9, 37);
const REASON =
  "SITE_BACKENDS is missing; the secret google_client_secret is missing";

function aReport(hold?: {
  atMs: number;
  version: string;
  reason: string;
}): DeployReport {
  return create(DeployReportSchema, {
    finishedAt: timestampFromMs(FINISHED),
    startedBy: DeployStarter.AUTOMATIC,
    exitCode: 0,
    tag: "abc1234",
    version: "v1.2",
    status: [{ name: "environment", value: "production" }],
    ...(hold
      ? {
          hold: {
            heldAt: timestampFromMs(hold.atMs),
            version: hold.version,
            reason: hold.reason,
          },
        }
      : {}),
  });
}

async function open(report: DeployReport) {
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
      getDeployReport: () => Promise.resolve({ report }),
      searchUsers: () => ({ users: [] }),
      listAuditLog: () => ({ entries: [] }),
    },
  });
  renderApp({ server, path: "/admin/deploys" });
  await screen.findByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
  });
  await act(async () => {
    users.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "w" } },
    });
    await settle();
  });
  await screen.findByText(headline(report));
}

const headline = (report: DeployReport) =>
  t("admin.deploys.succeeded", { what: report.version });

const precedes = (a: Node, b: Node) =>
  Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

const timeOf = (ms: number) =>
  document.querySelector<HTMLTimeElement>(
    `time[datetime="${new Date(ms).toISOString()}"]`,
  );

/** The reason, matched with no trimming or collapsing of its characters. */
const reasonElement = (reason: string) =>
  screen.getByText((_, element) => element?.textContent === reason, {
    selector: "main *",
  });

/** The held-since text around a time element. */
function sinceText(date: string) {
  return t.markup("admin.deploys.heldSince", {
    date,
    time: (chunks) => chunks,
  });
}

function expectHold(
  report: DeployReport,
  hold: { atMs: number; version: string; reason: string },
) {
  const below = screen.getByText(headline(report));

  const held = screen.getByText(
    t("admin.deploys.held", { version: hold.version }),
  );
  expect(precedes(held, below)).toBe(true);

  const time = timeOf(hold.atMs);
  expect(time, "a time element for when the hold was made").not.toBeNull();
  const shown = time?.textContent ?? "";
  expect(shown).not.toBe("");
  expect(time?.parentElement?.textContent).toBe(sinceText(shown));
  expect(precedes(time as Node, below)).toBe(true);

  expect(precedes(reasonElement(hold.reason), below)).toBe(true);
}

describe("the Deploys tab of a held environment", () => {
  const hold = { atMs: HELD, version: "v1.3", reason: REASON };

  it("shows the hold, its version, its time and its reason exactly as written, above the headline", async () => {
    const written = {
      ...hold,
      reason: "<b>A</b> &amp; {version}  is   'not' <time>valid</time>",
    };
    const report = aReport(written);
    await open(report);
    expectHold(report, written);
  });

  it("keeps the last deploy's own time apart from the hold's", async () => {
    const report = aReport(hold);
    await open(report);
    const held = timeOf(HELD);
    const finished = timeOf(FINISHED);
    expect(held).not.toBeNull();
    expect(finished).not.toBeNull();
    expect(held?.textContent).not.toBe(finished?.textContent);
    const below = screen.getByText(headline(report));
    expect(precedes(held as Node, below)).toBe(true);
    expect(precedes(below, finished as Node)).toBe(true);
  });
});

it("the Deploys tab shows nothing of a hold with none", async () => {
  await open(aReport());
  const page = document.querySelector("main")?.textContent ?? "";
  // The fixed words before each text's first placeholder or tag.
  for (const key of ["held", "heldSince"] as const) {
    const fixed = MESSAGES["en-GB"].admin.deploys[key].split(/[{<]/)[0] ?? "";
    expect(fixed, key).not.toBe("");
    expect(page).not.toContain(fixed);
  }
  expect(timeOf(FINISHED)).not.toBeNull();
});
