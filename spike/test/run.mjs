// Drives the spike through its scenarios in a real Chromium and prints what
// happened. Needs the compose stack up: (cd .. && docker compose up -d).
import { execSync } from "node:child_process";
import { chromium } from "playwright";

const CADDY = "spike-caddy-1";
const BACKEND = "spike-backend-1";
const sh = (cmd, env = {}) => execSync(cmd, { cwd: "..", env: { ...process.env, ...env }, stdio: ["ignore", "pipe", "pipe"] }).toString();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const results = [];
const report = (scenario, ok, detail) => {
  results.push({ scenario, ok, detail });
  console.log(`${ok ? "PASS" : "FAIL"}  ${scenario}\n      ${detail}`);
};

const browser = await chromium.launch();

async function open(url) {
  const ctx = await browser.newContext({ ignoreHTTPSErrors: true });
  const page = await ctx.newPage();
  const protocols = new Set();
  const cdp = await ctx.newCDPSession(page);
  await cdp.send("Network.enable");
  cdp.on("Network.responseReceived", (e) => {
    if (e.response.url.includes("/api/")) protocols.add(e.response.protocol);
  });
  await page.goto(url);
  const events = () => page.evaluate(() => window.spike.events());
  const waitFor = async (what, pred, timeoutMs) => {
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      const found = pred(await events());
      if (found) return found;
      if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
      await sleep(50);
    }
  };
  const bothLive = (from = 0) =>
    waitFor("both streams live", (ev) => {
      const live = ["a", "b"].map((t) => ev.slice(from).find((e) => e.topic === t && e.type === "message"));
      return live.every(Boolean) && live;
    }, 30000);
  await bothLive();
  return { ctx, page, events, waitFor, bothLive, protocols, close: () => ctx.close() };
}

const bumpDirect = (topic) =>
  JSON.parse(sh(`curl -s -X POST -H 'Content-Type: application/json' -d '{"topic":"${topic}"}' localhost:8081/spike.v1.SpikeService/Bump`)).version;

// 1, 6, 7: prompt delivery, two streams plus unary calls, both HTTP versions
// and both encodings.
for (const [name, url, wantProto] of [
  ["HTTP/2, binary", "https://localhost:8443/", "h2"],
  ["HTTP/2, JSON", "https://localhost:8443/?format=json", "h2"],
  ["HTTP/1.1, binary", "https://localhost:8444/", "http/1.1"],
]) {
  const p = await open(url);
  const mark = (await p.events()).length;
  for (let i = 0; i < 5; i++) {
    await p.page.evaluate((t) => window.spike.bump(t), i % 2 ? "a" : "b");
    await sleep(300);
  }
  await sleep(4500);
  const ev = (await p.events()).slice(mark);
  const snaps = ev.filter((e) => e.type === "message" && e.kind === "snapshot");
  const beats = ev.filter((e) => e.type === "message" && e.kind === "heartbeat" && e.topic === "a");
  const gaps = beats.slice(1).map((b, i) => b.at - beats[i].at);
  const maxLag = Math.max(...ev.filter((e) => e.type === "message").map((e) => e.lagMs));
  const reconnects = ev.filter((e) => e.type === "connecting").length;
  const protos = [...p.protocols].join(",");
  report(
    `Delivery over ${name}`,
    snaps.length === 5 && maxLag < 250 && reconnects === 0 && protos === wantProto && gaps.length >= 2 && gaps.every((g) => g < 2400),
    `5 bumps -> ${snaps.length} snapshots; worst delay ${maxLag} ms; heartbeat gaps ${gaps.join("/")} ms; reconnects ${reconnects}; protocol ${protos}`,
  );
  await p.close();
}

// 3: dead-but-open connection. Pausing Caddy freezes it with every
// connection left open, so nothing arrives and nothing closes.
{
  const p = await open("https://localhost:8443/?silence=6000");
  const mark = (await p.events()).length;
  const before = await p.page.evaluate(() => window.spike.versions());
  const pausedAt = Date.now();
  sh(`docker pause ${CADDY}`);
  let detail = "";
  try {
    const silent = await p.waitFor("silence to be noticed", (ev) => {
      const s = ["a", "b"].map((t) => ev.slice(mark).find((e) => e.topic === t && e.type === "silent"));
      return s.every(Boolean) && s;
    }, 20000);
    const noticedMs = Math.max(...silent.map((s) => s.at)) - pausedAt;
    const browserErrors = (await p.events()).slice(mark).filter((e) => e.type === "error" || e.type === "ended").length;
    const missed = [bumpDirect("a"), bumpDirect("a"), bumpDirect("a")].at(-1);
    await sleep(5000);
    const attemptsWhileDead = (await p.events()).slice(mark).filter((e) => e.type === "connecting").length;
    const resumeMark = (await p.events()).length;
    const unpausedAt = Date.now();
    sh(`docker unpause ${CADDY}`);
    const live = await p.bothLive(resumeMark);
    const recoveredMs = Math.max(...live.map((e) => e.at)) - unpausedAt;
    const a = live.find((e) => e.topic === "a");
    detail = `noticed after ${noticedMs} ms (limit set to 6000); browser reported ${browserErrors} errors on its own; ` +
      `${attemptsWhileDead} reconnect attempts while dead; live again within ${recoveredMs} ms of resuming Caddy; ` +
      `first message was a ${a.kind} at the missed version: ${a.version === missed}`;
    report("Dead-but-open connection", browserErrors === 0 && a.kind === "snapshot" && a.version === missed && BigInt(a.version) > BigInt(before.a), detail);
  } catch (err) {
    sh(`docker unpause ${CADDY} || true`);
    report("Dead-but-open connection", false, String(err));
  }
  await p.close();
}

// 4a: hard drop. Caddy is killed outright, then started again.
{
  const p = await open("https://localhost:8443/?silence=6000");
  const mark = (await p.events()).length;
  const killedAt = Date.now();
  sh(`docker kill ${CADDY}`);
  const failed = await p.waitFor("the drop to be seen", (ev) => {
    const s = ["a", "b"].map((t) => ev.slice(mark).find((e) => e.topic === t && ["error", "ended", "silent"].includes(e.type)));
    return s.every(Boolean) && s;
  }, 20000);
  const seenMs = Math.max(...failed.map((e) => e.at)) - killedAt;
  const missed = bumpDirect("b");
  await sleep(3000);
  const resumeMark = (await p.events()).length;
  const startedAt = Date.now();
  sh(`docker start ${CADDY}`);
  const live = await p.bothLive(resumeMark);
  const b = live.find((e) => e.topic === "b");
  report("Hard drop (Caddy killed)", b.version === missed,
    `seen as "${failed[0].type}" within ${seenMs} ms; live again within ${Math.max(...live.map((e) => e.at)) - startedAt} ms of restarting Caddy; missed update delivered: ${b.version === missed}`);
  await p.close();
}

// 4b: the network path is cut with nothing closed, then restored. Chromium's
// own offline emulation is no use here: it fails new requests but leaves open
// streams receiving.
{
  const p = await open("https://localhost:8443/?silence=6000");
  const mark = (await p.events()).length;
  const cutAt = Date.now();
  sh(`docker network disconnect spike_default ${CADDY}`);
  let detail;
  let ok = false;
  try {
    const seen = await p.waitFor("the cut to be seen", (ev) => {
      const s = ["a", "b"].map((t) => ev.slice(mark).find((e) => e.topic === t && ["error", "ended", "silent"].includes(e.type)));
      return s.every(Boolean) && s;
    }, 20000);
    const missed = bumpDirect("a");
    await sleep(3000);
    const resumeMark = (await p.events()).length;
    const backAt = Date.now();
    sh(`docker network connect spike_default ${CADDY}`);
    const live = await p.bothLive(resumeMark);
    const a = live.find((e) => e.topic === "a");
    ok = a.version === missed;
    detail = `seen as "${seen.map((e) => e.type).join("/")}" within ${Math.max(...seen.map((e) => e.at)) - cutAt} ms; live again within ${Math.max(...live.map((e) => e.at)) - backAt} ms of restoring the network; missed update delivered: ${ok}`;
  } catch (err) {
    sh(`docker network connect spike_default ${CADDY} || true`);
    detail = String(err);
  }
  report("Network cut with nothing closed", ok, detail);
  await p.close();
}

// 5: clean backend stop, then start.
{
  const p = await open("https://localhost:8443/?silence=6000");
  const mark = (await p.events()).length;
  const termAt = Date.now();
  sh(`docker kill -s TERM ${BACKEND}`);
  const ended = await p.waitFor("streams to end", (ev) => {
    const s = ["a", "b"].map((t) => ev.slice(mark).find((e) => e.topic === t && ["ended", "error", "silent"].includes(e.type)));
    return s.every(Boolean) && s;
  }, 20000);
  const endedMs = Math.max(...ended.map((e) => e.at)) - termAt;
  await sleep(3000);
  const down = (await p.events()).slice(mark);
  const attempts = down.filter((e) => e.type === "connecting" && e.topic === "a").length;
  const downErrors = [...new Set(down.filter((e) => e.type === "error").map((e) => e.message))];
  const resumeMark = (await p.events()).length;
  const startAt = Date.now();
  sh(`docker start ${BACKEND}`);
  const live = await p.bothLive(resumeMark);
  report("Clean backend stop", ended.every((e) => e.type === "ended") && endedMs < 1500,
    `streams closed as "${ended.map((e) => e.type).join("/")}" within ${endedMs} ms of the stop signal; ${attempts} attempts while down, errors: ${JSON.stringify(downErrors)}; live again within ${Math.max(...live.map((e) => e.at)) - startAt} ms of restarting it`);
  await p.close();
}

// 2: idle survival. Heartbeats 30 s apart, watched for 150 s.
{
  sh("docker compose up -d backend", { HEARTBEAT_MS: "30000" });
  await sleep(1500);
  const p = await open("https://localhost:8443/?silence=95000");
  const mark = (await p.events()).length;
  await sleep(150000);
  const ev = (await p.events()).slice(mark);
  const beats = ev.filter((e) => e.type === "message" && e.kind === "heartbeat" && e.topic === "a").length;
  const reconnects = ev.filter((e) => e.type === "connecting").length;
  report("Idle stream for 150 s, heartbeat every 30 s", beats === 5 && reconnects === 0, `${beats} heartbeats; reconnects ${reconnects}`);
  await p.close();
  sh("docker compose up -d backend", { HEARTBEAT_MS: "2000" });
}

await browser.close();
console.log(`\n${results.filter((r) => r.ok).length}/${results.length} passed`);
process.exit(results.every((r) => r.ok) ? 0 : 1);
