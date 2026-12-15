import { toApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { newTraceId } from "../api/traceId";
import type { ListFinishedGamesResponse } from "../gen/nommie/v1/lobby_pb";
import { Backoff } from "../live/backoff";
import type { ConnectivitySource } from "../live/connectivity";
import type { LiveDeps } from "../live/liveStream";
import { pause } from "../live/pause";

/** The finished games of the signed-in user, a page at a time. */
export interface FinishedGames {
  /**
   * One page, asked for again after every failure until it is answered.
   * Resolves to null when `stop` is aborted or nobody is signed in.
   */
  readonly page: (
    pageSize: number,
    pageToken: string,
    stop: AbortSignal,
  ) => Promise<ListFinishedGamesResponse | null>;
}

/**
 * Every failure but `UNAUTHENTICATED`, which the API's client reports to
 * the session, is retried by the back-off, so a list heals itself as the
 * live lists beside it do. A request that fails reports to `connectivity`
 * for the reconnecting indicator until it is answered or stopped; one
 * answered at once never touches it.
 */
export function createFinishedGames(api: Api, deps: LiveDeps): FinishedGames {
  return {
    async page(pageSize, pageToken, stop) {
      const backoff = new Backoff(deps.random);
      let source: ConnectivitySource | null = null;
      // Read through a function: the signal is aborted while the loop awaits.
      const stopped = () => stop.aborted;
      try {
        while (!stopped()) {
          try {
            return await api.lobby.listFinishedGames(
              { pageSize, pageToken },
              { signal: stop },
            );
          } catch (reason) {
            if (stopped()) return null;
            // An error that is not an ApiError arose in the browser, with no
            // call of its own; it gets an id so that it can still be reported.
            const error = toApiError(reason, newTraceId());
            if (error.code === "UNAUTHENTICATED") return null;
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
    },
  };
}
