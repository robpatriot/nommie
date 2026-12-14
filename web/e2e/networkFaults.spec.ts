import { expect, test, type Browser, type Page } from "@playwright/test";
import { startForwarder, type Forwarder } from "./forwarder";
import { fillBid, makeMove, playUntil, statusLine } from "./play";
import {
  launchThrough,
  passTime,
  signIn,
  troubleOn,
  type Person,
} from "./players";

// The limits below are set from the page's timings in
// web/src/live/timings.ts: 25 s of silence before a stream is torn down
// (SILENCE_LIMIT_MS), 2 s before the indicator shows (INDICATOR_DELAY_MS),
// 10 s as the longest wait between retries, 12.5 s with jitter
// (RETRY_CAP_MS, RETRY_JITTER), and about 10 s for Chromium to give up a
// dead HTTP/2 connection. A change to a timing may need a limit changed.

/** Test 1, real time: 25 s silence + 12.5 s longest retry wait + about 10 s for the browser to drop a dead connection = 47.5 s, with a margin. */
const STRAND_RECOVERY_MS = 60_000;

/** Test 2, page time passed after the refusal: the 2 s indicator delay, with a margin. */
const REFUSED_JUMP_MS = 5_000;

/** Real time for the indicator to show after a jump: the 2 s delay is passed in the jump, so this is the machine's margin. */
const INDICATOR_SHOWS_MS = 5_000;

/** Test 2, page time passed more during the outage: 5 s + 40 s = 45 s since the refusal began. */
const OUTAGE_JUMP_MS = 40_000;

/** Test 2, page time passed after the restore: the longest retry wait, 10 s plus 25% jitter = 12.5 s, with a margin. */
const RESTORED_JUMP_MS = 15_000;

/** Test 2, real time for the page to recover after that jump: the connect and a stream's first update, with the jump's 15 s as margin. */
const RESTORED_RECOVERY_MS = 15_000;

/** Test 3, page time passed while silent: the 25 s silence limit + the 2 s indicator delay + a margin = 30 s. */
const SILENT_JUMP_MS = 30_000;

/** Test 3, page time passed after the restore: the 25 s silence limit of the attempt left hanging + the 12.5 s longest wait before the next = 37.5 s, with a margin. */
const SILENT_RESTORED_JUMP_MS = 40_000;

/**
 * Test 3, real time after that jump, with no further jump: usually about 10 s
 * for the browser to give up the dead HTTP/2 connection (an unanswered
 * ping). Chromium checks a connection only when a request starts on it after
 * about 10 s of nothing received, so when no request during the jumps made it
 * check, the next chance is the page's next attempt: 25 s (the silence limit
 * of an attempt started on it) + 12.5 s (the longest retry wait) + 10 s (the
 * ping) = 47.5 s, with a margin.
 */
const SILENT_RECOVERY_MS = 60_000;

/** The game goes on: real time for the other person's page to show a change after the cut person's move. */
const GOES_ON_MS = 30_000;

/** Reaching a test's starting point: the other person's and the AI players' moves. */
const TURN_MS = 60_000;

interface Rig {
  readonly forwarder: Forwarder;
  readonly cutBrowser: Browser;
  readonly cut?: Person;
  readonly other?: Person;
}

let rig: Rig | undefined;

function people(): { forwarder: Forwarder; cut: Person; other: Person } {
  if (rig?.cut === undefined || rig.other === undefined) {
    throw new Error("the people were not signed in");
  }
  return { forwarder: rig.forwarder, cut: rig.cut, other: rig.other };
}

test.beforeAll(async ({ browser, playwright }, testInfo) => {
  const forwarder = await startForwarder();
  const cutBrowser = await launchThrough(playwright.chromium, forwarder, {
    headless: testInfo.project.use.headless,
  });
  // Kept before signing in, so that afterAll closes them if sign-in fails.
  rig = { forwarder, cutBrowser };
  const other = await signIn(browser, "Other");
  const cut = await signIn(cutBrowser, "Cut");
  await cut.page.clock.install();
  rig = { forwarder, cutBrowser, cut, other };
});

test.afterAll(async () => {
  if (rig === undefined) return;
  await rig.cutBrowser.close();
  await rig.forwarder.close();
  rig = undefined;
});

test.afterEach(() => {
  rig?.forwarder.restore();
});

/** The indicator: a status that holds "Reconnecting…". */
function indicator(page: Page) {
  return page.getByRole("status").filter({ hasText: "Reconnecting…" });
}

function yourTurn(page: Page) {
  return statusLine(page).filter({ hasText: /^Your turn to / });
}

function waitingFor(page: Page, name: string) {
  return statusLine(page).filter({
    hasText: new RegExp(`^Waiting for ${name} to (bid|choose trumps|play)$`),
  });
}

/**
 * Loads the first page afresh in both pages, then starts a game of the two
 * people and two AI players, both people ready, and starts it.
 */
async function startGame(): Promise<void> {
  const { cut, other } = people();
  await other.page.goto("/");
  await cut.page.goto("/");
  await other.page.getByRole("button", { name: "Create game" }).click();
  await expect(other.page).toHaveURL(/\/games\//);
  await cut.page.goto(other.page.url());
  // A room action based on a version the other person's action has just
  // moved on is refused, so each person's action is seen to finish before
  // the other's starts.
  await cut.page.getByRole("button", { name: "Take a seat" }).click();
  await expect(
    cut.page.getByRole("button", { name: "I’m ready" }),
  ).toBeVisible();
  await expect(
    other.page.getByText(cut.name, { exact: true }).first(),
  ).toBeVisible();
  const addAI = other.page.getByRole("button", { name: "Add AI player" });
  await addAI.click();
  await addAI.click();
  await other.page.getByRole("button", { name: "I’m ready" }).click();
  await expect(
    other.page.getByRole("button", { name: "Mark not ready" }),
  ).toBeVisible();
  await expect(
    cut.page
      .getByText("Ready players")
      .locator("xpath=following-sibling::p[1]"),
  ).toHaveText("3/4");
  await cut.page.getByRole("button", { name: "I’m ready" }).click();
  const start = other.page.getByRole("button", { name: "Start game" });
  await expect(start).toBeEnabled();
  await start.click();
}

/**
 * Plays until the other person's status line reads "Your turn to …" and the
 * cut person's reads "Waiting for {other} to …".
 */
async function reachOthersTurn(): Promise<void> {
  const { cut, other } = people();
  await Promise.all([
    playUntil(cut.page, waitingFor(cut.page, other.name)),
    playUntil(other.page, yourTurn(other.page)),
  ]);
  await expect(yourTurn(other.page)).toBeVisible();
  await expect(waitingFor(cut.page, other.name)).toBeVisible();
}

/** The other person plays every turn they get until they wait for the cut person. */
async function otherPlaysOn(): Promise<void> {
  const { cut, other } = people();
  await playUntil(other.page, waitingFor(other.page, cut.name));
}

/** The game goes on, as the plan defines it. */
async function gameGoesOn(): Promise<void> {
  const { cut, other } = people();
  if ((await yourTurn(cut.page).count()) === 0) {
    await Promise.all([
      playUntil(cut.page, yourTurn(cut.page)),
      playUntil(other.page, waitingFor(other.page, cut.name)),
    ]);
  }
  await expect(yourTurn(cut.page)).toBeVisible();
  await expect(waitingFor(other.page, cut.name)).toBeVisible({
    timeout: TURN_MS,
  });
  const noted = (await statusLine(other.page).innerText()).trim();
  await makeMove(cut.page);
  await expect(statusLine(other.page).filter({ hasText: noted })).toHaveCount(
    0,
    { timeout: GOES_ON_MS },
  );
}

/** Neither page showed what it should not have. */
async function expectNoTrouble(): Promise<void> {
  const { cut, other } = people();
  expect(
    await troubleOn(other.page),
    "trouble on the other person's page",
  ).toEqual([]);
  const cutTrouble = await troubleOn(cut.page);
  expect(
    cutTrouble.filter((note) => note.startsWith("error toast:")),
    "error toasts on the cut person's page",
  ).toEqual([]);
}

test("a connection that dies without a word is left by the page unaided", async () => {
  const { forwarder, cut } = people();
  await startGame();
  await reachOthersTurn();

  forwarder.strand();
  expect(forwarder.dead).toBeGreaterThanOrEqual(1);
  await otherPlaysOn();

  await expect(yourTurn(cut.page)).toBeVisible({
    timeout: STRAND_RECOVERY_MS,
  });
  await gameGoesOn();
  await expectNoTrouble();
});

test("a long outage, with moves missed and the turn arriving during it", async () => {
  const { forwarder, cut } = people();
  await startGame();
  await reachOthersTurn();

  forwarder.refuse();
  await passTime(cut.page, REFUSED_JUMP_MS);
  await expect(indicator(cut.page)).toBeVisible({
    timeout: INDICATOR_SHOWS_MS,
  });

  await otherPlaysOn();

  await passTime(cut.page, OUTAGE_JUMP_MS);
  await expect(indicator(cut.page)).toBeVisible();
  await expect(yourTurn(cut.page)).toHaveCount(0);

  forwarder.restore();
  await passTime(cut.page, RESTORED_JUMP_MS);
  // One deadline for both: they run together.
  await Promise.all([
    expect(indicator(cut.page)).toHaveCount(0, {
      timeout: RESTORED_RECOVERY_MS,
    }),
    expect(yourTurn(cut.page)).toBeVisible({
      timeout: RESTORED_RECOVERY_MS,
    }),
  ]);

  await gameGoesOn();
  await expectNoTrouble();
});

test("a move made while the network is silent is not lost", async () => {
  const { forwarder, cut, other } = people();
  await startGame();
  await Promise.all([
    playUntil(other.page, waitingFor(other.page, cut.name)),
    expect(statusLine(cut.page)).toHaveText("Your turn to bid", {
      timeout: TURN_MS,
    }),
  ]);
  await expect(statusLine(cut.page)).toHaveText("Your turn to bid");
  await expect(statusLine(other.page)).toHaveText(
    `Waiting for ${cut.name} to bid`,
  );

  forwarder.silence();
  // Submitted as makeMove does, but without waiting for the server's
  // answer, which the silent path never gives.
  await fillBid(cut.page);
  await cut.page.getByRole("button", { name: "Submit bid" }).click();

  await passTime(cut.page, SILENT_JUMP_MS);
  await expect(indicator(cut.page)).toBeVisible({
    timeout: INDICATOR_SHOWS_MS,
  });
  await expect(statusLine(other.page)).toHaveText(
    `Waiting for ${cut.name} to bid`,
  );

  forwarder.restore();
  await passTime(cut.page, SILENT_RESTORED_JUMP_MS);
  // One deadline for all three: they run together.
  await Promise.all([
    expect(
      statusLine(other.page).filter({
        hasText: `Waiting for ${cut.name} to bid`,
      }),
    ).toHaveCount(0, { timeout: SILENT_RECOVERY_MS }),
    expect(indicator(cut.page)).toHaveCount(0, {
      timeout: SILENT_RECOVERY_MS,
    }),
    expect(
      cut.page.getByRole("button", { name: "Submit bid", disabled: false }),
    ).toHaveCount(0, { timeout: SILENT_RECOVERY_MS }),
  ]);

  await gameGoesOn();
  await expectNoTrouble();
});
