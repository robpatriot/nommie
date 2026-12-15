import { defineConfig, devices } from "@playwright/test";

// Run by scripts/test e2e against local staging, which it has just started.
export default defineConfig({
  testDir: ".",
  outputDir: "../test-results",
  // One for each file: a file's own tests run one after another. The files
  // run at once against one site, so they share no person or game. They also
  // share the site's sign-in limit: 10 requests at once from one address, two
  // for each person who signs in (internal/api/api.go). Two files fit at
  // once; a third worker would not.
  workers: 2,
  retries: 0,
  // A whole game, with every pause ended at once, takes a few minutes.
  timeout: 6 * 60 * 1000,
  reporter: "line",
  use: {
    baseURL: "https://localhost:8443",
    // Local staging's certificate is signed by Caddy's own authority.
    ignoreHTTPSErrors: true,
    locale: "en-GB",
    trace: "retain-on-failure",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
