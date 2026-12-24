import { randomBytes } from "node:crypto";
import {
  expect,
  type Browser,
  type BrowserType,
  type Page,
} from "@playwright/test";
import type { Forwarder } from "./forwarder";

/** Where the site is served; the browser's connections to it are forwarded. */
const SITE = "localhost:8443";

/** A real pause after each second passed, so work a timer starts can finish. */
const SETTLE_MS = 100;

/** A person signed in to the site, in a browser context of their own. */
export interface Person {
  readonly name: string;
  readonly page: Page;
  /**
   * What the site's content policy blocked on any page this person has been
   * on, sign-in included, as the browser reported it.
   */
  readonly violations: readonly string[];
}

/** What a page showed that it should not have during a game. */
interface Trouble {
  __trouble?: string[];
}

/** The function of the page that tells the test of a policy violation. */
interface PolicyWatch {
  __policyViolation?: (what: string) => void;
}

/**
 * Signs a new person in through the site's link and the fake identity
 * provider's form. Each run's people are new: the email has a random part,
 * unless the test names one.
 */
export async function signIn(
  browser: Browser,
  label: string,
  email?: string,
): Promise<Person> {
  const tag = randomBytes(4).toString("hex");
  const name = `${label} ${tag}`;
  const context = await browser.newContext();
  await context.addInitScript(watchForTrouble);
  // Kept outside the page, so that what one page reports outlives it.
  const violations: string[] = [];
  await context.exposeFunction("__policyViolation", (what: string) => {
    violations.push(what);
  });
  await context.addInitScript(watchThePolicy);
  const page = await context.newPage();
  await page.goto("/");
  await page.getByRole("link", { name: "Sign in" }).click();
  await page
    .getByLabel("Email", { exact: true })
    .fill(email ?? `e2e-${tag}@example.test`);
  await page.getByLabel("Name", { exact: true }).fill(name);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(
    page.getByRole("button", { name: `Account menu, ${name}` }),
  ).toBeVisible();
  return { name, page, violations };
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

/** Runs in the page: reports each thing the content policy blocks. */
function watchThePolicy() {
  document.addEventListener("securitypolicyviolation", (event) => {
    (window as PolicyWatch).__policyViolation?.(
      `${event.effectiveDirective} blocked ${event.blockedURI} on ${location.pathname}`,
    );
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

/**
 * A Chromium whose connections to the site go through the forwarder. Only
 * the host's address is mapped, so the page's address, its cookies and
 * sign-in are what they are for anyone else, and the fake identity
 * provider, on another port, is reached directly.
 */
export function launchThrough(
  chromium: BrowserType,
  forwarder: Forwarder,
  use: { headless?: boolean },
): Promise<Browser> {
  return chromium.launch({
    headless: use.headless,
    args: [
      `--host-resolver-rules=MAP ${SITE} 127.0.0.1:${String(forwarder.port)}`,
    ],
  });
}

/**
 * Passes `ms` of the page's clock, a second at a time, with a real pause
 * after each second so that work a timer starts can finish. Each second is
 * passed with `fastForward`, which fires a timer that falls due once and
 * none that its callback starts; `runFor` would fire those too, within the
 * step, as no real network would let them. The page's clock must have been
 * installed.
 */
export async function passTime(page: Page, ms: number): Promise<void> {
  for (let left = ms; left > 0; left -= 1000) {
    await page.clock.fastForward(Math.min(left, 1000));
    await page.waitForTimeout(SETTLE_MS);
  }
}
