import { expect, test, type Locator, type Page } from "@playwright/test";
import { signIn } from "./players";

/** The address local staging makes an admin. */
const ADMIN_EMAIL = "admin@example.test";

/** Each theme by its name on the settings page and on the page's root. */
const THEMES = [
  { label: "Standard", theme: "standard" },
  { label: "High Roller", theme: "high_roller" },
  { label: "Oldtime", theme: "oldtime" },
] as const;

interface Visit {
  readonly what: string;
  readonly path: string;
  /** What shows that the page has its own content. */
  readonly content: (page: Page) => readonly Locator[];
}

function heading(page: Page, name: string): Locator {
  return page.getByRole("heading", { name, exact: true });
}

/** Every page of the site but the game's, whose address is not fixed. */
const PAGES: readonly Visit[] = [
  {
    what: "the lobby",
    path: "/",
    content: (page) => [page.getByRole("button", { name: "Create game" })],
  },
  {
    what: "settings",
    path: "/settings",
    content: (page) => [
      heading(page, "Settings"),
      page.getByRole("group", { name: "Theme" }),
    ],
  },
  {
    what: "history",
    path: "/history",
    content: (page) => [
      heading(page, "Game history"),
      page
        .getByText("You haven’t finished a game yet.")
        .or(page.getByRole("link", { name: "View game" }))
        .first(),
    ],
  },
  {
    what: "stats",
    path: "/stats",
    content: (page) => [
      heading(page, "What the cards have to say."),
      page
        .getByText("No game has been finished yet.")
        .or(heading(page, "How it plays out"))
        .first(),
    ],
  },
  {
    what: "the guide",
    path: "/guide",
    content: (page) => [heading(page, "Player Guide")],
  },
  {
    what: "the admin page of users",
    path: "/admin/users",
    content: (page) => [
      heading(page, "Users"),
      page.getByRole("main").getByRole("listitem").first(),
    ],
  },
  {
    what: "the admin page of the audit log",
    path: "/admin/audit",
    content: (page) => [
      heading(page, "Audit log"),
      page
        .getByText("Nothing has been recorded yet.")
        .or(page.getByRole("main").getByRole("listitem"))
        .first(),
    ],
  },
  {
    what: "the admin page of deploys",
    path: "/admin/deploys",
    content: (page) => [
      heading(page, "Deploys"),
      page.getByText(/No deploy has left a report|The last deploy, of/),
    ],
  },
  {
    what: "an unknown address",
    path: "/no/such/page",
    content: (page) => [page.getByText("There’s nothing at this address.")],
  },
];

/** The theme the page shows: its root names every theme but Standard. */
function themeOf(page: Page): Promise<string> {
  return page.evaluate(
    () => document.documentElement.dataset.theme ?? "standard",
  );
}

/** Chooses a theme on the settings page, and waits until it is stored. */
async function chooseTheme(page: Page, label: string): Promise<void> {
  await page.goto("/settings");
  const button = page
    .getByRole("group", { name: "Theme" })
    .getByRole("button", { name: new RegExp(`^${label}`) });
  await expect(button).toBeVisible();
  if ((await button.getAttribute("aria-pressed")) === "true") return;
  const stored = page.waitForResponse((response) =>
    response.url().endsWith("/SetSetting"),
  );
  await button.click();
  expect((await stored).ok(), `storing the theme ${label}`).toBe(true);
  await expect(button).toHaveAttribute("aria-pressed", "true");
}

test("an admin's pages raise no policy violation in any theme", async ({
  browser,
}) => {
  const admin = await signIn(browser, "Admin", ADMIN_EMAIL);
  const { page } = admin;

  await page.getByRole("button", { name: "Create game" }).click();
  const dialog = page.getByRole("dialog", { name: "Name your game" });
  await dialog.getByLabel("Game name (optional)").fill(`${admin.name} table`);
  await dialog.getByRole("button", { name: "Create game" }).click();
  await expect(page).toHaveURL(/\/games\//);
  const game: Visit = {
    what: "a game being set up",
    path: new URL(page.url()).pathname,
    content: (shown) => [shown.getByRole("button", { name: "Add AI player" })],
  };

  let seen = 0;
  for (const { label, theme } of THEMES) {
    await chooseTheme(page, label);
    for (const visit of [...PAGES, game]) {
      const where = `${visit.what} in ${label}`;
      await page.goto(visit.path);
      for (const content of visit.content(page)) {
        await expect(content, where).toBeVisible();
      }
      await expect.poll(() => themeOf(page), { message: where }).toBe(theme);
      // Fonts are asked for only once text needs them.
      await page.evaluate(() => document.fonts.ready.then(() => true));
      expect
        .soft(admin.violations.slice(seen), `policy violations on ${where}`)
        .toEqual([]);
      seen = admin.violations.length;
    }
  }
  expect(admin.violations, "policy violations on any page").toEqual([]);
});

test("an inline script added to a page does not run, and is reported", async ({
  browser,
}) => {
  const person = await signIn(browser, "Inline");
  const before = person.violations.length;

  // An inline script that may run does so as it is added.
  const ran = await person.page.evaluate(() => {
    const script = document.createElement("script");
    script.textContent = "document.documentElement.dataset.injected = 'ran';";
    document.head.append(script);
    return document.documentElement.dataset.injected ?? null;
  });

  expect(ran, "the added script ran").toBeNull();
  await expect
    .poll(() => person.violations.slice(before))
    .toContainEqual(expect.stringMatching(/^script-src\S* blocked inline /));
});
