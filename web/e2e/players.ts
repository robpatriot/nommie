import { randomBytes } from "node:crypto";
import { expect, type Browser, type Page } from "@playwright/test";

/** A person signed in to the site, in a browser context of their own. */
export interface Person {
  readonly name: string;
  readonly page: Page;
}

/** What a page showed that it should not have during a game. */
interface Trouble {
  __trouble?: string[];
}

/**
 * Signs a new person in through the site's link and the fake identity
 * provider's form. Each run's people are new: the email has a random part.
 */
export async function signIn(browser: Browser, label: string): Promise<Person> {
  const tag = randomBytes(4).toString("hex");
  const name = `${label} ${tag}`;
  const context = await browser.newContext();
  await context.addInitScript(watchForTrouble);
  const page = await context.newPage();
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page
    .getByLabel("Email", { exact: true })
    .fill(`e2e-${tag}@example.test`);
  await page.getByLabel("Name", { exact: true }).fill(name);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(
    page.getByRole("heading", { name: `Welcome, ${name}` }),
  ).toBeVisible();
  return { name, page };
}

/**
 * Runs in the page: keeps a note of each error toast and of the
 * "reconnecting" indicator, should either ever show. An error toast is an
 * alert inside the toasts' region.
 */
function watchForTrouble() {
  const seen = new Set<string>();
  (window as Trouble).__trouble = [];
  const look = () => {
    const region = document.querySelector(
      'section[aria-label="Notifications"]',
    );
    if (!region) return;
    const notes: string[] = [];
    for (const alert of region.querySelectorAll('[role="alert"]')) {
      notes.push(`error toast: ${alert.textContent}`);
    }
    if (region.textContent.includes("Reconnecting…")) {
      notes.push("the reconnecting indicator");
    }
    for (const note of notes) {
      if (seen.has(note)) continue;
      seen.add(note);
      (window as Trouble).__trouble?.push(note);
    }
  };
  new MutationObserver(look).observe(document, {
    subtree: true,
    childList: true,
    characterData: true,
  });
}

/**
 * What the page showed of error toasts and the reconnecting indicator. It
 * fails if the page had nothing watching, or no region to watch.
 */
export async function troubleOn(page: Page): Promise<string[]> {
  await expect(
    page.getByRole("region", { name: "Notifications" }),
  ).toBeAttached();
  const trouble = await page.evaluate(() => (window as Trouble).__trouble);
  expect(trouble, "nothing watched the page for trouble").toBeDefined();
  return trouble ?? [];
}
