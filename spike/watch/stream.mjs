// Signs in through the fake identity provider, stays on the home page,
// which holds the WatchUser stream open, and prints one line for each event
// of each WatchUser request, read from Chromium's DevTools protocol:
//
//   <epoch ms> <ISO time> <request> start|status <code> trace <id>|first-bytes|end|failed <why>
//
// A stream is working once its first bytes have arrived with status 200.
//
//   node stream.mjs [seconds]     (default 120)
import { chromium } from "playwright";

const site = "https://localhost:8443";
const seconds = Number(process.argv[2] ?? 120);

const browser = await chromium.launch({
  // The browser reaches the provider at the URL the backends use.
  args: ["--host-resolver-rules=MAP fakeidp 127.0.0.1"],
});
const context = await browser.newContext({ ignoreHTTPSErrors: true });
const page = await context.newPage();

const watched = new Map(); // CDP request id -> { n, sawBytes }
let count = 0;
const say = (n, what) => {
  const now = Date.now();
  console.log(`${now} ${new Date(now).toISOString()} #${n} ${what}`);
};

const cdp = await context.newCDPSession(page);
await cdp.send("Network.enable");
cdp.on("Network.requestWillBeSent", (e) => {
  if (!e.request.url.includes("/WatchUser")) return;
  const n = ++count;
  watched.set(e.requestId, { n, sawBytes: false });
  say(n, "start");
});
cdp.on("Network.responseReceived", (e) => {
  const w = watched.get(e.requestId);
  if (w) {
    const h = Object.fromEntries(Object.entries(e.response.headers).map(([k, v]) => [k.toLowerCase(), v]));
    say(w.n, `status ${e.response.status} trace ${h["x-trace-id"] ?? "-"}`);
  }
});
cdp.on("Network.dataReceived", (e) => {
  const w = watched.get(e.requestId);
  if (w && !w.sawBytes) {
    w.sawBytes = true;
    say(w.n, `first-bytes ${e.dataLength}`);
  }
});
cdp.on("Network.loadingFinished", (e) => {
  const w = watched.get(e.requestId);
  if (w) say(w.n, "end");
});
cdp.on("Network.loadingFailed", (e) => {
  const w = watched.get(e.requestId);
  if (w) say(w.n, `failed ${e.errorText}${e.canceled ? " (cancelled)" : ""}`);
});

await page.goto(`${site}/api/auth/sign-in?return_to=%2F`);
await page.fill('input[name="email"]', "watcher@example.com");
await page.fill('input[name="name"]', "Watcher");
await page.click('button[value="allow"]');
await page.waitForURL(`${site}/`);
console.error(`signed in; watching for ${seconds}s`);

await page.waitForTimeout(seconds * 1000);
await browser.close();
