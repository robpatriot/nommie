import { expect } from "@playwright/test";
import type { Person } from "./players";

/**
 * Creates a game through the host's lobby and sets its table: the guest
 * seated by the "Join" of the game's card in their lobby, two AI players,
 * both people ready. It ends with the host's
 * "Start game" button enabled, and does not press it. Returns the game's
 * name.
 *
 * A room action based on a version the other person's action has just
 * moved on is refused, so each person's action is seen to reach the other
 * person's page before the other acts.
 */
export async function setTable(host: Person, guest: Person): Promise<string> {
  // The host's name is new on each run, so the table's is too.
  const table = `${host.name} table`;
  await host.page.getByRole("button", { name: "Create game" }).click();
  const dialog = host.page.getByRole("dialog", { name: "Name your game" });
  await dialog.getByLabel("Game name (optional)").fill(table);
  await dialog.getByRole("button", { name: "Create game" }).click();
  await expect(host.page).toHaveURL(/\/games\//);
  // The guest is in the lobby, where the new game shows by itself.
  await guest.page
    .getByRole("article", { name: table })
    .getByRole("button", { name: "Join" })
    .click();
  await expect(guest.page).toHaveURL(host.page.url());
  await expect(
    guest.page.getByRole("button", { name: "I’m ready" }),
  ).toBeVisible();
  await expect(
    host.page.getByText(guest.name, { exact: true }).first(),
  ).toBeVisible();
  const addAI = host.page.getByRole("button", { name: "Add AI player" });
  await addAI.click();
  await addAI.click();
  await host.page.getByRole("button", { name: "I’m ready" }).click();
  await expect(
    host.page.getByRole("button", { name: "Mark not ready" }),
  ).toBeVisible();
  await expect(
    guest.page
      .getByText("Ready players")
      .locator("xpath=following-sibling::p[1]"),
  ).toHaveText("3/4");
  await guest.page.getByRole("button", { name: "I’m ready" }).click();
  await expect(
    host.page.getByRole("button", { name: "Start game" }),
  ).toBeEnabled();
  return table;
}
