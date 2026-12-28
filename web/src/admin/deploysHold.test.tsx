// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { act, screen } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { describe, expect, it, vi } from "vitest";
import {
  DeployReportSchema,
  DeployStarter,
  type DeployReport,
} from "../gen/nommie/v1/admin_pb";
import { LOCALES, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp } from "../test/renderApp";

const FINISHED = Date.UTC(2026, 11, 20, 14, 5);
const HELD = Date.UTC(2026, 11, 23, 9, 37);
const REASON =
  "SITE_BACKENDS is missing; the secret google_client_secret is missing";

function aReport(
  hold?: { atMs: number; version: string; reason: string },
  exitCode = 0,
): DeployReport {
  return create(DeployReportSchema, {
    finishedAt: timestampFromMs(FINISHED),
    startedBy: DeployStarter.AUTOMATIC,
    exitCode,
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

const translator = (locale: Locale) =>
  createTranslator({ locale, messages: MESSAGES[locale] });

async function open(report: DeployReport, locale: Locale = "en-GB") {
  const tr = translator(locale);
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
  renderApp({ server, path: "/admin/deploys", languages: [locale] });
  await screen.findByRole("button", {
    name: tr("header.account.menu", { name: "Ada" }),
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
  await screen.findByText(headline(report, locale));
}

const headline = (report: DeployReport, locale: Locale = "en-GB") =>
  report.exitCode === 0
    ? translator(locale)("admin.deploys.succeeded", { what: report.version })
    : translator(locale)("admin.deploys.failed", {
        what: report.version,
        code: String(report.exitCode),
      });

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

/** The held-since text around a time element, as the locale words it. */
function sinceText(locale: Locale, date: string) {
  return translator(locale).markup("admin.deploys.heldSince", {
    date,
    time: (chunks) => chunks,
  });
}

function expectHold(
  report: DeployReport,
  hold: { atMs: number; version: string; reason: string },
  locale: Locale = "en-GB",
) {
  const below = screen.getByText(headline(report, locale));

  const held = screen.getByText(
    translator(locale)("admin.deploys.held", { version: hold.version }),
  );
  expect(precedes(held, below)).toBe(true);

  const time = timeOf(hold.atMs);
  expect(time, "a time element for when the hold was made").not.toBeNull();
  const shown = time?.textContent ?? "";
  expect(shown).not.toBe("");
  expect(time?.parentElement?.textContent).toBe(sinceText(locale, shown));
  expect(precedes(time as Node, below)).toBe(true);

  expect(precedes(reasonElement(hold.reason), below)).toBe(true);
}

describe("the Deploys tab of a held environment", () => {
  const hold = { atMs: HELD, version: "v1.3", reason: REASON };

  it.each([0, 1])(
    "shows the hold, its version, time and reason above the headline of a deploy that exited %s",
    async (exitCode) => {
      const report = aReport(hold, exitCode);
      await open(report);
      expectHold(report, hold);
    },
  );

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

  it.each([
    "SITE_BACKENDS is a whole number above 0",
    "no values are stored; the secret google_client_secret is missing",
    "<b>A</b> &amp; {version}  is   'not' <time>valid</time>",
  ])("shows the reason exactly as written: %s", async (reason) => {
    const written = { ...hold, reason };
    const report = aReport(written);
    await open(report);
    expectHold(report, written);
  });
});

describe("the Deploys tab with no hold", () => {
  it.each(LOCALES)("shows nothing of a hold in %s", async (locale) => {
    const report = aReport();
    await open(report, locale);
    const page = document.querySelector("main")?.textContent ?? "";
    // The fixed words before each text's first placeholder or tag.
    for (const key of ["held", "heldSince"] as const) {
      const fixed = MESSAGES[locale].admin.deploys[key].split(/[{<]/)[0] ?? "";
      expect(fixed, key).not.toBe("");
      expect(page).not.toContain(fixed);
    }
    expect(page).not.toContain("SITE_BACKENDS");
    expect(document.querySelectorAll("time")).toHaveLength(1);
    expect(timeOf(FINISHED)).not.toBeNull();
  });
});

describe("the hold's texts", () => {
  it.each(LOCALES)(
    "%s has both, with the version and the date in a time element",
    (locale) => {
      const { held, heldSince } = MESSAGES[locale].admin.deploys;
      expect(held).toContain("{version}");
      expect(heldSince).toContain("<time>{date}</time>");
    },
  );

  it.each(LOCALES)("%s renders them above the headline", async (locale) => {
    const hold = { atMs: HELD, version: "v1.3", reason: REASON };
    const report = aReport(hold);
    await open(report, locale);
    expectHold(report, hold, locale);
  });
});
