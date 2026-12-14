import { expect } from "@playwright/test";
import type { Person } from "./players";

/**
 * Creates a game from the host's page and sets its table: the guest
 * seated, two AI players, both people ready. It ends with the host's
 * "Start game" button enabled, and does not press it.
 *
 * A room action based on a version the other person's action has just
 * moved on is refused, so each person's action is seen to reach the other
 * person's page before the other acts.
 */
export async function setTable(host: Person, guest: Person): Promise<void> {
  await host.page.getByRole("button", { name: "Create game" }).click();
  await expect(host.page).toHaveURL(/\/games\//);
  await guest.page.goto(host.page.url());
  await guest.page.getByRole("button", { name: "Take a seat" }).click();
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
}
