import { reportedToApp, toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import { Backoff } from "./backoff";
import type { ConnectivitySource } from "./connectivity";
import type { LiveDeps } from "./liveStream";
import { pause } from "./pause";

/**
 * Makes `call` until it is answered. Resolves to null when `stop` is
 * aborted, nobody is signed in, or the page is too old to be served.
 */
export type Retried = <T>(
  call: (signal: AbortSignal) => Promise<T>,
  stop: AbortSignal,
) => Promise<T | null>;

/**
 * Every failure but those the API's client reports to the app, signed out
 * and too old, is retried by the back-off, so a paged list heals itself as
 * the live lists do. A call that fails reports to `connectivity` for the
 * reconnecting indicator until it is answered or stopped; one answered at
 * once never touches it.
 */
export function createRetried(deps: LiveDeps): Retried {
  return async (call, stop) => {
    const backoff = new Backoff(deps.random);
    let source: ConnectivitySource | null = null;
    // Read through a function: the signal is aborted while the loop awaits.
    const stopped = () => stop.aborted;
    try {
      while (!stopped()) {
        try {
          return await call(stop);
        } catch (reason) {
          if (stopped()) return null;
          // An error that is not an ApiError arose in the browser, with no
          // call of its own; it gets an id so that it can still be reported.
          const error = toApiError(reason, newTraceId());
          if (reportedToApp(error)) return null;
          source ??= deps.connectivity.source();
          source.down(error);
          const wait = backoff.after(error);
          await pause(deps.clock, deps.wake, wait.ms, stop, wait.floor);
        }
      }
      return null;
    } finally {
      source?.close();
    }
  };
}
