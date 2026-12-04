import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { SpikeService } from "./gen/spike/v1/spike_pb";
import { Watcher, type Message, type WatcherEvent } from "./watcher";

const params = new URLSearchParams(location.search);
const useBinary = params.get("format") !== "json";
const silenceMs = Number(params.get("silence") ?? 6000);

const transport = createConnectTransport({ baseUrl: "/api", useBinaryFormat: useBinary });
const client = createClient(SpikeService, transport);

type Logged = WatcherEvent & { topic: string; at: number };
const events: Logged[] = [];
const logEl = document.getElementById("log")!;
const statusEl = document.getElementById("status")!;
const t0 = Date.now();

function record(topic: string, e: WatcherEvent): void {
  const logged = { ...e, topic, at: Date.now() };
  events.push(logged);
  const detail = Object.entries(e)
    .filter(([k]) => k !== "type")
    .map(([k, v]) => `${k}=${String(v)}`)
    .join(" ");
  logEl.textContent += `${String(((logged.at - t0) / 1000).toFixed(2)).padStart(8)}s  ${topic}  ${e.type}  ${detail}\n`;
  logEl.scrollTop = logEl.scrollHeight;
}

async function* open(topic: string, lastVersion: bigint, signal: AbortSignal): AsyncIterable<Message> {
  for await (const res of client.watch({ topic, lastVersion }, { signal })) {
    const k = res.kind;
    if (k.case === "snapshot" || k.case === "heartbeat") {
      yield { kind: k.case, version: k.value.version, sentUnixMs: Number(k.value.sentUnixMs) };
    }
  }
}

const watchers = Object.fromEntries(
  ["a", "b"].map((topic) => {
    const cell = document.createElement("div");
    statusEl.append(cell);
    const w = new Watcher({
      open: (lastVersion, signal) => open(topic, lastVersion, signal),
      onEvent: (e) => {
        record(topic, e);
        cell.textContent = `${topic}: ${e.type} v${String(w.version)}`;
      },
      silenceMs,
      backoffMinMs: 250,
      backoffMaxMs: 5000,
    });
    w.start();
    return [topic, w];
  }),
);

async function bump(topic: string): Promise<string> {
  const started = Date.now();
  try {
    const res = await client.bump({ topic });
    record(topic, { type: "error", message: `bump ok v${String(res.version)} in ${String(Date.now() - started)}ms` });
    return String(res.version);
  } catch (err) {
    record(topic, { type: "error", message: `bump failed: ${err instanceof Error ? err.message : String(err)}` });
    throw err;
  }
}

for (const topic of ["a", "b"]) {
  document.getElementById(`bump-${topic}`)!.addEventListener("click", () => void bump(topic));
}
for (const name of ["online", "focus"]) {
  window.addEventListener(name, () => Object.values(watchers).forEach((w) => w.retryNow()));
}

function protocols(): string[] {
  return [
    ...new Set(
      (performance.getEntriesByType("resource") as PerformanceResourceTiming[])
        .filter((r) => r.name.includes("/api/"))
        .map((r) => r.nextHopProtocol),
    ),
  ];
}
setInterval(() => {
  document.getElementById("proto")!.textContent =
    `  format=${useBinary ? "binary" : "json"}  protocol=${protocols().join(",") || "?"}`;
}, 1000);

// For the driving script.
Object.assign(window, {
  spike: {
    events: () => events.map((e) => ({ ...e, version: "version" in e ? String(e.version) : undefined, lastVersion: undefined })),
    bump,
    versions: () => Object.fromEntries(Object.entries(watchers).map(([t, w]) => [t, String(w.version)])),
    protocols,
  },
});
