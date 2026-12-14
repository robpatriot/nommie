import { execFile } from "node:child_process";
import { expect, type Page } from "@playwright/test";

const BACKEND_SERVICE = "nommie-local_backend";
const WATCH_GAME = "/nommie.v1.GameService/WatchGame";

/**
 * Logs are read from a minute before this run began. Asked for all of
 * them, `docker service logs` has been seen to print slowly and never exit,
 * leaving out the newest lines; asked for recent ones, it exits at once.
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

/**
 * The recent logs of every backend task. `docker service logs` may still
 * not exit, so it is ended after ten seconds and what it printed by then is
 * used.
 */
function serviceLogs(): Promise<string> {
  return new Promise((resolve) => {
    execFile(
      "docker",
      ["service", "logs", "--since", SINCE, BACKEND_SERVICE],
      { timeout: 10_000, maxBuffer: 256 * 1024 * 1024 },
      (_error, stdout, stderr) => {
        resolve(stdout + stderr);
      },
    );
  });
}

/**
 * The backend task (its short id, as the labelled log shows it) whose log
 * holds the `stream opened` line of the stream with this trace id, or
 * undefined if no such line has arrived.
 */
function taskOfStream(logs: string, traceId: string): string | undefined {
  for (const line of logs.split("\n")) {
    if (!line.includes(`"msg":"stream opened"`) || !line.includes(traceId)) {
      continue;
    }
    const label = line.split(" ")[0]?.split("@")[0] ?? "";
    return label.split(".").at(-1);
  }
  return undefined;
}

/** The backend task that holds the stream with this trace id. */
export async function backendOf(traceId: string): Promise<string> {
  let task: string | undefined;
  await expect
    .poll(
      async () => {
        task = taskOfStream(await serviceLogs(), traceId);
        return task;
      },
      {
        message: `no backend logged opening the stream ${traceId}`,
        intervals: [1_000],
        timeout: 10_000,
      },
    )
    .toBeTruthy();
  return task ?? "";
}
