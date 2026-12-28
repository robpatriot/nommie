import { Code, ConnectError } from "@connectrpc/connect";
import type { Clock } from "../live/clock";
import { CALL_LIMIT_MS } from "../live/timings";

/**
 * Runs one request, and gives it up when it has had no whole answer within
 * `CALL_LIMIT_MS`: the browser sets no limit of its own, so a request on a
 * dead connection would otherwise wait for minutes. Giving up aborts the
 * signal handed to `run` and fails with `DeadlineExceeded`. The caller's
 * `signal`, if given, still ends the request at once.
 *
 * Connect's own time limit is not used: it runs on the browser's timers,
 * which a test cannot advance, and as a transport's default it would end
 * streams too.
 */
export async function limited<T>(
  clock: Clock,
  run: (signal: AbortSignal) => Promise<T>,
  signal?: AbortSignal,
): Promise<T> {
  const controller = new AbortController();
  const stop = () => {
    controller.abort(signal?.reason);
  };
  if (signal?.aborted) stop();
  signal?.addEventListener("abort", stop);

  let cancel = () => {};
  const passed = new Promise<never>((_, reject) => {
    cancel = clock.setTimeout(() => {
      const reason = new ConnectError("no answer", Code.DeadlineExceeded);
      reject(reason);
      controller.abort(reason);
    }, CALL_LIMIT_MS);
  });
  try {
    return await Promise.race([run(controller.signal), passed]);
  } finally {
    cancel();
    signal?.removeEventListener("abort", stop);
  }
}
