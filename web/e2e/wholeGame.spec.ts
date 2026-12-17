import { expect, test, type Page } from "@playwright/test";
import { backendOf, gameStreams, openStream } from "./backends";
import { playGame } from "./play";
import { signIn, troubleOn } from "./players";
import { setTable } from "./room";

/**
 * How many times the second person may move their game stream. Tests running
 * beside this one open connections too, so where a move lands is close to
 * chance: the number makes it all but impossible to run out by bad luck.
 */
const MOVES = 20;

/** Each player's final score, by name, as the Game Over page's "Scores" table gives it. */
async function finalScores(
  page: Page,
  names: readonly string[],
): Promise<Record<string, string>> {
  const table = page.getByRole("table", { name: "Scores" });
  const scores: Record<string, string> = {};
  for (const name of names) {
    const row = table
      .getByRole("row")
      .filter({ has: page.getByText(name, { exact: true }) });
    scores[name] = (await row.getByRole("cell").textContent()) ?? "";
  }
  return scores;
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

// This test alone covers: the two people's game streams held for the whole
// game through Caddy, on different backends, never reopened (a stream that
// lives through many silence-limit periods, which also tests cross-backend
// fan-out); the page's state carried through 26 rounds; the
// 2-card rounds (12 to 15, only in the middle), where the bid control must
// mark the zero-bid limit and the dealer's bar; and both pages agreeing on
// the final scores.
test("two people and two AI players play a whole game, each on a backend of their own", async ({
  browser,
}) => {
  const host = await signIn(browser, "Host");
  const guest = await signIn(browser, "Guest");
  const hostStreams = gameStreams(host.page);
  const guestStreams = gameStreams(guest.page);

  const table = await setTable(host, guest);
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
  await Promise.all([playGame(host.page), playGame(guest.page)]);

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

  const names = await playerNames(host.page);
  expect(names).toHaveLength(4);
  expect(names).toEqual(expect.arrayContaining([host.name, guest.name]));
  expect(await finalScores(guest.page, names)).toEqual(
    await finalScores(host.page, names),
  );

  expect(await troubleOn(host.page), "trouble on the host's page").toEqual([]);
  expect(await troubleOn(guest.page), "trouble on the guest's page").toEqual(
    [],
  );

  // The finished game is in the host's history, in the lobby and on the
  // history page, and leads back to its Game Over page.
  const gameUrl = host.page.url();
  await host.page.getByRole("button", { name: "Leave" }).click();
  await expect(host.page).not.toHaveURL(/\/games\//);
  const recent = host.page
    .getByRole("region", { name: "Recently finished" })
    .getByRole("article", { name: table });
  await expect(recent).toContainText(host.name);
  await expect(recent).toContainText(guest.name);
  await host.page.getByRole("link", { name: "All finished games" }).click();
  await expect(host.page).toHaveURL(/\/history$/);
  const row = host.page.getByRole("article", { name: table });
  await expect(row).toContainText(host.name);
  await expect(row).toContainText(guest.name);
  await row.getByRole("link", { name: "View game" }).click();
  await expect(host.page).toHaveURL(gameUrl);
  await expect(host.page.getByText("Game complete")).toBeVisible();
  expect(await troubleOn(host.page), "trouble on the host's page").toEqual([]);
});
