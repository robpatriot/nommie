import { spawn } from "node:child_process";
import { expect, type Page } from "@playwright/test";

const BACKEND_SERVICE = "nommie-local_backend";
const WATCH_GAME = "/nommie.v1.GameService/WatchGame";

/**
 * Logs are read from a minute before this run began. Asked for all of
 * them, `docker service logs` has been seen to print slowly, leaving out
 * the newest lines.
 */
const SINCE = new Date(Date.now() - 60_000).toISOString();

/**
 * The game streams a page opens: the trace id of each `WatchGame` answer,
 * in order, and the number of `WatchGame` requests made. The last trace id
 * is the page's open stream.
 */
export interface GameStreams {
  readonly traceIds: string[];
  requests: number;
}

/** Starts keeping the page's game streams. Call it before the page opens one. */
export function gameStreams(page: Page): GameStreams {
  const streams: GameStreams = { traceIds: [], requests: 0 };
  page.on("request", (request) => {
    if (new URL(request.url()).pathname.endsWith(WATCH_GAME)) {
      streams.requests++;
    }
  });
  page.on("response", (response) => {
    if (!new URL(response.url()).pathname.endsWith(WATCH_GAME)) return;
    const id = response.headers()["x-trace-id"];
    if (id) streams.traceIds.push(id);
  });
  return streams;
}

/** The trace id of the page's open game stream, once its answer has come. */
export async function openStream(streams: GameStreams): Promise<string> {
  await expect
    .poll(() => streams.traceIds.length, {
      message: "the page opened no game stream",
      timeout: 15_000,
    })
    .toBeGreaterThan(0);
  return streams.traceIds.at(-1) ?? "";
}

/** How long a lookup waits for the backend to log the stream's opening. */
const LOOKUP_TIMEOUT = 10_000;

/**
 * The backend task that holds the stream with this trace id: the short task
 * id from the label of its `stream opened` line.
 *
 * The log is followed, not read once: `docker service logs` has been seen
 * to print the line and then never exit, so a read that waits for it to
 * exit can miss a line it already has. The process is stopped as soon as
 * the line is seen, at the deadline, and if the worker exits first.
 */
export function backendOf(traceId: string): Promise<string> {
  const failure = `no backend logged opening the stream ${traceId}`;
  return new Promise((resolve, reject) => {
    const logs = spawn(
      "docker",
      ["service", "logs", "--follow", "--since", SINCE, BACKEND_SERVICE],
      { stdio: ["ignore", "pipe", "pipe"] },
    );
    let done = false;
    const stop = () => logs.kill("SIGKILL");
    const deadline = setTimeout(() => {
      finish();
      reject(new Error(failure));
    }, LOOKUP_TIMEOUT);
    function finish() {
      done = true;
      clearTimeout(deadline);
      process.off("exit", stop);
      stop();
    }
    process.once("exit", stop);

    // The service writes its log to both streams, and a chunk can end
    // part-way through a line: each stream keeps its unfinished line.
    // Docker's own complaints arrive on stderr; the last line is kept for
    // the failure message.
    let lastErrorLine = "";
    const partials = new Map<NodeJS.ReadableStream, string>();
    const scan = (line: string) => {
      const task = taskOfStreamLine(line, traceId);
      if (!task) return false;
      finish();
      resolve(task);
      return true;
    };
    for (const stream of [logs.stdout, logs.stderr]) {
      partials.set(stream, "");
      stream.setEncoding("utf8");
      stream.on("data", (chunk: string) => {
        if (done) return;
        const lines = ((partials.get(stream) ?? "") + chunk).split("\n");
        partials.set(stream, lines.pop() ?? "");
        for (const line of lines) {
          if (scan(line)) return;
          if (stream === logs.stderr && line.trim()) lastErrorLine = line;
        }
      });
    }
    logs.on("error", (error) => {
      if (done) return;
      finish();
      reject(new Error(`${failure}: ${error.message}`));
    });
    // `close`, unlike `exit`, comes after both streams have delivered all
    // they read, so a line printed just before docker ended is not lost.
    logs.on("close", (code, signal) => {
      if (done) return;
      for (const line of partials.values()) {
        if (scan(line)) return;
      }
      finish();
      const ended = signal ?? `code ${String(code)}`;
      const reason = partials.get(logs.stderr)?.trim() || lastErrorLine;
      reject(
        new Error(
          `${failure}: docker service logs ended (${ended}) ${reason}`.trim(),
        ),
      );
    });
  });
}

/**
 * The backend task (its short id, as the labelled log shows it) if this
 * line is the `stream opened` line of the stream with this trace id.
 */
function taskOfStreamLine(line: string, traceId: string): string | undefined {
  if (!line.includes(`"msg":"stream opened"`) || !line.includes(traceId)) {
    return undefined;
  }
  const label = line.split(" ")[0]?.split("@")[0] ?? "";
  return label.split(".").at(-1) || undefined;
}
