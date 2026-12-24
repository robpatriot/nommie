import { expect, test, type Page } from "@playwright/test";
import { backendOf, gameStreams, openStream } from "./backends";
import { playUntil } from "./play";
import { signIn, troubleOn } from "./players";
import { setTable } from "./room";

/**
 * How many times the second person may move their game stream. Tests running
 * beside this one open connections too, so where a move lands is close to
 * chance: the number makes it all but impossible to run out by bad luck.
 */
const MOVES = 20;

/** The round both pages play up to, and stop at once it begins. */
const LAST_ROUND = 3;

/**
 * The game's round, as the page's facts give it, once it is `round`. Unlike
 * the hold at a round's end, which a page may leave before it is seen, it
 * stays until the round is over.
 */
function inRound(page: Page, round: number) {
  return page
    .locator('dt:text-is("Round") + dd')
    .filter({ hasText: new RegExp(`^${String(round)}$`) });
}

/** Each player's score, by name, as the page's "Scores" table gives it. */
async function scores(
  page: Page,
  names: readonly string[],
): Promise<Record<string, string>> {
  const table = page.getByRole("table", { name: "Scores" });
  const byName: Record<string, string> = {};
  for (const name of names) {
    const row = table
      .getByRole("row")
      .filter({ has: page.getByText(name, { exact: true }) });
    byName[name] = (await row.getByRole("cell").textContent()) ?? "";
  }
  return byName;
}

/** The names of the table's players, without the marks a page adds to them. */
async function playerNames(page: Page): Promise<string[]> {
  const headers = page
    .getByRole("table", { name: "Scores" })
    .getByRole("rowheader");
  // The name is the first part of the header; "you", "AI" and "leading"
  // follow it.
  return headers.locator(":scope > span > span:first-child").allTextContents();
}

// What only the real stack shows: the two people's game streams held
// through Caddy, on different backends, and never reopened while every
// move of two rounds reaches both pages through them. The rules of play,
// the pages' handling of each update and the end of a game are left to
// the API's whole-game test and the pages' own tests.
test("two people and two AI players play on, each on a backend of their own", async ({
  browser,
}) => {
  const host = await signIn(browser, "Host");
  const guest = await signIn(browser, "Guest");
  const hostStreams = gameStreams(host.page);
  const guestStreams = gameStreams(guest.page);

  await setTable(host, guest);
  const start = host.page.getByRole("button", { name: "Start game" });

  // Nothing chooses a backend: each new connection goes to one in turn.
  // The guest leaves the game's page and comes back to it, which opens a
  // new game stream and nothing else, until the two people's streams are
  // held by different backends.
  // Each person's request count is kept as their stream is read, so that
  // any stream opened after it shows at the end.
  const hostStream = await openStream(hostStreams);
  const hostRequests = hostStreams.requests;
  const hostBackend = await backendOf(hostStream);
  let guestStream = await openStream(guestStreams);
  let guestRequests = guestStreams.requests;
  let guestBackend = await backendOf(guestStream);
  for (let move = 0; guestBackend === hostBackend; move++) {
    expect(
      move,
      `both game streams stayed on backend ${hostBackend}`,
    ).toBeLessThan(MOVES);
    const opened = guestStreams.traceIds.length;
    await guest.page
      .getByRole("navigation", { name: "Breadcrumb" })
      .getByRole("link", { name: "Lobby" })
      .click();
    await expect(guest.page).not.toHaveURL(/\/games\//);
    await guest.page.goBack();
    await expect
      .poll(() => guestStreams.traceIds.length)
      .toBeGreaterThan(opened);
    guestStream = await openStream(guestStreams);
    guestRequests = guestStreams.requests;
    guestBackend = await backendOf(guestStream);
  }

  await start.click();
  await Promise.all([
    playUntil(host.page, inRound(host.page, LAST_ROUND)),
    playUntil(guest.page, inRound(guest.page, LAST_ROUND)),
  ]);

  // No game stream was reopened, so every move reached each page through
  // the backend found above.
  expect(hostStreams.requests, "the host's game stream was reopened").toBe(
    hostRequests,
  );
  expect(hostStreams.traceIds.at(-1)).toBe(hostStream);
  expect(guestStreams.requests, "the guest's game stream was reopened").toBe(
    guestRequests,
  );
  expect(guestStreams.traceIds.at(-1)).toBe(guestStream);

  // Scores change only as a round ends, so both pages, in the same round,
  // show the same.
  const names = await playerNames(host.page);
  expect(names).toHaveLength(4);
  expect(names).toEqual(expect.arrayContaining([host.name, guest.name]));
  expect(await scores(guest.page, names)).toEqual(
    await scores(host.page, names),
  );

  expect(host.violations, "policy violations on the host's page").toEqual([]);
  expect(guest.violations, "policy violations on the guest's page").toEqual([]);
  expect(await troubleOn(host.page), "trouble on the host's page").toEqual([]);
  expect(await troubleOn(guest.page), "trouble on the guest's page").toEqual(
    [],
  );
});
