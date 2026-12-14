import { expect, test, type Page } from "@playwright/test";
import { backendOf, gameStreams, openStream } from "./backends";
import { playGame } from "./play";
import { signIn, troubleOn } from "./players";

/** How many times the second person may move their game stream. */
const MOVES = 8;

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

test("two people and two AI players play a whole game, each on a backend of their own", async ({
  browser,
}) => {
  const host = await signIn(browser, "Host");
  const guest = await signIn(browser, "Guest");
  const hostStreams = gameStreams(host.page);
  const guestStreams = gameStreams(guest.page);

  await host.page.getByRole("button", { name: "Create game" }).click();
  await expect(host.page).toHaveURL(/\/games\//);
  await guest.page.goto(host.page.url());
  await guest.page.getByRole("button", { name: "Take a seat" }).click();
  const addAI = host.page.getByRole("button", { name: "Add AI player" });
  await addAI.click();
  await addAI.click();
  await host.page.getByRole("button", { name: "I’m ready" }).click();
  await guest.page.getByRole("button", { name: "I’m ready" }).click();
  const start = host.page.getByRole("button", { name: "Start game" });
  await expect(start).toBeEnabled();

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
    await guest.page.getByRole("link", { name: "Nommie" }).click();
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
});
