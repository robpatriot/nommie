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
import { createGame, setTable } from "./room";

// The limits below are set from the page's timings in
// web/src/live/timings.ts: 25 s of silence before a stream is torn down
// (SILENCE_LIMIT_MS), 12 s before a new stream that has sent nothing is torn
// down (FIRST_MESSAGE_LIMIT_MS), 2 s before the indicator shows
// (INDICATOR_DELAY_MS), 0.5 s as the first wait after a failure, 0.625 s
// with jitter (FIRST_RETRY_MS, RETRY_JITTER), 10 s as the longest wait,
// 12.5 s with jitter (RETRY_CAP_MS), and about 10 s for Chromium to give up
// a dead HTTP/2 connection. A stream torn down for silence is opened again
// at once. A change to a timing may need a limit changed.

/** Test 1, real time: 25 s silence + about 10 s for the browser to drop the dead connection under the attempt opened at once after it + 0.625 s first retry wait = about 35.6 s, with a margin. */
const STRAND_RECOVERY_MS = 45_000;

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

/** Test 3, page time passed after the restore: the 12 s first-message limit of the attempt left hanging, with a margin. The next attempt is opened at once. */
const SILENT_RESTORED_JUMP_MS = 15_000;

/**
 * Test 3, real time after that jump, with no further jump. Chromium checks
 * a connection only when a request starts on it after about 10 s of nothing
 * received, and the jumps take less real time than that, so no attempt
 * during them starts the check. The attempt opened at the end of the last
 * jump waits out its 12 s first-message limit in real time, more than
 * Chromium's 10 s, so the attempt after it starts the check: 12 s + 10 s
 * (the unanswered ping) + 0.625 s (the first retry wait) = about 22.6 s,
 * with a margin. Runs take about 22 s.
 */
const SILENT_RECOVERY_MS = 30_000;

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

// Each test runs in a worker of its own. A worker runs beforeAll for itself,
// so every test has its own people, forwarder and cut-off browser.
test.describe.configure({ mode: "parallel" });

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
  return statusLine(page).filter({ hasText: /Turn: You$/ });
}

function waitingFor(page: Page, name: string) {
  return statusLine(page).filter({
    hasText: new RegExp(`Turn: ${name}$`),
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
  await setTable(other, cut);
  await other.page.getByRole("button", { name: "Start game" }).click();
}

/**
 * Plays until the other person's status line ends "Turn: You" and the cut
 * person's ends "Turn: {other}".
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
    [...other.violations, ...cut.violations],
    "policy violations on either page",
  ).toEqual([]);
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
  const { forwarder, cut, other } = people();
  await startGame();
  await reachOthersTurn();

  // A second tab shares the connection that dies, and shows what the lobby's
  // and the user's streams deliver.
  const lobby = await cut.page.context().newPage();
  await lobby.goto("/");
  const secondTable = `${other.name} more`;
  const secondGame = lobby.getByRole("article", { name: secondTable });
  const nextGame = lobby.getByRole("link", { name: "Next game, 1 waiting" });
  await expect(
    lobby.getByRole("article", { name: `${other.name} table` }),
  ).toBeVisible();
  await expect(secondGame).toHaveCount(0);
  await expect(nextGame).toHaveCount(0);

  forwarder.strand();
  expect(forwarder.dead).toBeGreaterThanOrEqual(1);
  await otherPlaysOn();
  // From another page, so that the first stays on the game.
  const creator = await other.page.context().newPage();
  await creator.goto("/");
  await createGame(creator, secondTable);

  // One deadline for all three: they run together.
  await Promise.all([
    expect(yourTurn(cut.page)).toBeVisible({ timeout: STRAND_RECOVERY_MS }),
    expect(secondGame).toBeVisible({ timeout: STRAND_RECOVERY_MS }),
    expect(nextGame).toBeVisible({ timeout: STRAND_RECOVERY_MS }),
  ]);
  await gameGoesOn();
  await expectNoTrouble();
  expect(await troubleOn(creator), "trouble on the creating page").toEqual([]);
  expect(
    (await troubleOn(lobby)).filter((note) => note.startsWith("error toast:")),
    "error toasts on the lobby tab",
  ).toEqual([]);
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
    expect(statusLine(cut.page)).toHaveText("Bidding Turn: You", {
      timeout: TURN_MS,
    }),
  ]);
  await expect(statusLine(cut.page)).toHaveText("Bidding Turn: You");
  await expect(statusLine(other.page)).toHaveText(`Bidding Turn: ${cut.name}`);

  forwarder.silence();
  // Submitted as makeMove does, but without waiting for the server's
  // answer, which the silent path never gives.
  await fillBid(cut.page);
  await cut.page.getByRole("button", { name: "Submit bid" }).click();

  await passTime(cut.page, SILENT_JUMP_MS);
  await expect(indicator(cut.page)).toBeVisible({
    timeout: INDICATOR_SHOWS_MS,
  });
  await expect(statusLine(other.page)).toHaveText(`Bidding Turn: ${cut.name}`);

  forwarder.restore();
  await passTime(cut.page, SILENT_RESTORED_JUMP_MS);
  // One deadline for all three: they run together.
  await Promise.all([
    expect(
      statusLine(other.page).filter({
        hasText: `Bidding Turn: ${cut.name}`,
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
