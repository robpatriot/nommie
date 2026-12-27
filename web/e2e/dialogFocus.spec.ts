import { expect, test, type Locator, type Page } from "@playwright/test";
import { signIn } from "./players";

/**
 * Opens a dialog from its opener in each way a person may, closes it in each
 * way it offers, and sees the opener have the focus again. Only a browser
 * makes the page behind an open dialog inert.
 */
async function closesBackToOpener(
  page: Page,
  opener: Locator,
  dialog: Locator,
  button: string,
): Promise<void> {
  const openings = [
    {
      how: "opened from the keyboard",
      open: async () => {
        await opener.focus();
        await page.keyboard.press("Enter");
      },
    },
    { how: "opened by pointer", open: () => opener.click() },
  ];
  const closings = [
    { how: "Escape", close: () => page.keyboard.press("Escape") },
    {
      how: `its ${button} button`,
      close: () => dialog.getByRole("button", { name: button }).click(),
    },
    // The page's corner, which lies outside the dialog.
    { how: "the backdrop", close: () => page.mouse.click(2, 2) },
  ];

  for (const { how: opened, open } of openings) {
    for (const { how: closed, close } of closings) {
      const what = `${opened}, closed by ${closed}`;
      await open();
      await expect(dialog, what).toBeVisible();
      await close();
      await expect(dialog, what).toHaveCount(0);
      await expect(opener, what).toBeFocused();
    }
  }
}

test("Create game and the score sheet give their opener the focus back", async ({
  browser,
}) => {
  const person = await signIn(browser, "Focus");
  const { page } = person;

  const create = page.getByRole("button", { name: "Create game" });
  const newGame = page.getByRole("dialog", { name: "Name your game" });
  await closesBackToOpener(page, create, newGame, "Cancel");

  await create.click();
  await newGame.getByRole("button", { name: "Create game" }).click();
  await expect(page).toHaveURL(/\/games\//);

  // A table of one person and three AI players. Each action is seen done
  // before the next, which is based on the version it made.
  const addAI = page.getByRole("button", { name: "Add AI player" });
  for (let seated = 1; seated <= 3; seated++) {
    await addAI.click();
    await expect(
      page.getByRole("button", { name: /^Remove AI from seat/ }),
    ).toHaveCount(seated);
  }
  await page.getByRole("button", { name: "I’m ready" }).click();
  await page.getByRole("button", { name: "Start game" }).click();
  // The bid's field takes the focus when the person's turn comes, which may be
  // after some AI players have bid. Nothing moves until they bid.
  await expect(page.getByLabel("Your bid")).toBeFocused();

  await closesBackToOpener(
    page,
    page.getByRole("button", { name: "Score sheet" }),
    page.getByRole("dialog", { name: "Score sheet" }),
    "Close",
  );
});
