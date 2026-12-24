import { defineConfig, devices } from "@playwright/test";

// Run by scripts/test e2e against local staging, which it has just started.
export default defineConfig({
  testDir: ".",
  outputDir: "../test-results",
  // One for each fault test in networkFaults.spec.ts, one for
  // twoBackends.spec.ts and one for pages.spec.ts, so nothing waits for a
  // free worker. Each runs against the one site with its own people, so
  // they share no person or game. They share the site's sign-in limit,
  // which local staging raises with SIGN_IN_BURST (deploy/stack.local.yaml)
  // so that their sign-ins at once fit.
  workers: 5,
  retries: 0,
  // The longest test, cut off from the network, runs for under a minute;
  // this leaves room for a slow machine and fails a hung test soon.
  timeout: 2 * 60 * 1000,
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
