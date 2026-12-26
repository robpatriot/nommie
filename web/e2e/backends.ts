import { execFile } from "node:child_process";
import { setTimeout as sleep } from "node:timers/promises";
import { promisify } from "node:util";
import { expect, type Page } from "@playwright/test";

const BACKEND_SERVICE = "nommie-local_backend";
const WATCH_GAME = "/nommie.v1.GameService/WatchGame";

/** Logs are read from a minute before this run began, not from their start. */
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

/** How long a lookup waits for a backend to log the stream's opening. */
const LOOKUP_TIMEOUT = 10_000;

/** How long a lookup rests before it reads the logs again. */
const LOOKUP_INTERVAL = 200;

const run = promisify(execFile);

/** Runs docker, stopping it if it has not ended by the deadline. */
function docker(deadline: number, ...args: string[]) {
  return run("docker", args, {
    // A read begun just before the deadline still gets time to end.
    timeout: Math.max(1_000, deadline - Date.now()),
    killSignal: "SIGKILL",
    maxBuffer: 64 * 1024 * 1024,
  });
}

/** Each running backend's container id and its log. */
async function backendLogs(deadline: number): Promise<[string, string][]> {
  const list = await docker(
    deadline,
    "ps",
    "--quiet",
    "--filter",
    `label=com.docker.swarm.service.name=${BACKEND_SERVICE}`,
  );
  const containers = list.stdout.split("\n").filter(Boolean);
  return Promise.all(
    containers.map(async (id): Promise<[string, string]> => {
      const log = await docker(deadline, "logs", "--since", SINCE, id);
      return [id, `${log.stdout}\n${log.stderr}`];
    }),
  );
}

/**
 * The backend that holds the stream with this trace id: the container whose
 * log has its `stream opened` line.
 *
 * Each container's log is read by itself, because `docker service logs` can
 * stop partway through one backend's log and say nothing of it.
 */
export async function backendOf(traceId: string): Promise<string> {
  const failure = `no backend logged opening the stream ${traceId}`;
  const deadline = Date.now() + LOOKUP_TIMEOUT;
  for (;;) {
    const logs = await backendLogs(deadline).catch((error: unknown) => {
      throw new Error(`${failure}: ${String(error)}`, { cause: error });
    });
    const holder = logs.find(([, log]) => opensStream(log, traceId));
    if (holder) return holder[0];
    if (Date.now() >= deadline) {
      const read = logs.map(([id]) => id).join(", ") || "none running";
      throw new Error(`${failure} (read: ${read})`);
    }
    await sleep(LOOKUP_INTERVAL);
  }
}

/** Whether the log holds the `stream opened` line of this trace id. */
function opensStream(log: string, traceId: string): boolean {
  return log
    .split("\n")
    .some(
      (line) =>
        line.includes(`"msg":"stream opened"`) && line.includes(traceId),
    );
}
