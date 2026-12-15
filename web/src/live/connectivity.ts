import type { ApiError } from "../api/apiError";
import type { Clock } from "./clock";
import { INDICATOR_DELAY_MS } from "./timings";

/** What the "reconnecting" indicator shows. */
export interface ConnectivityState {
  /** Some connection has been without a working stream for INDICATOR_DELAY_MS. */
  readonly reconnecting: boolean;
  /** The latest failure of such a connection, if it failed rather than ended. */
  readonly failure: ApiError | null;
}

/**
 * One connection's report: each live stream, start-up while it retries,
 * and a request for finished games while it retries, holds one.
 */
export interface ConnectivitySource {
  /** The connection works. */
  readonly up: () => void;
  /**
   * The connection does not work. The indicator shows once it has not worked
   * for INDICATOR_DELAY_MS; a later call does not restart that time.
   */
  readonly down: (failure?: ApiError) => void;
  /** The connection is gone, and has nothing more to report. */
  readonly close: () => void;
}

/**
 * The state of every connection the page holds, created outside React. The
 * indicator shows while any of them has been down long enough.
 */
export interface Connectivity {
  readonly get: () => ConnectivityState;
  readonly subscribe: (listener: () => void) => () => void;
  readonly source: () => ConnectivitySource;
}

interface Report {
  reconnecting: boolean;
  failure: ApiError | null;
  /** When the failure arrived, by the order of all failures. */
  failureOrder: number;
}

const CONNECTED: ConnectivityState = { reconnecting: false, failure: null };

export function createConnectivity(clock: Clock): Connectivity {
  const reports = new Set<Report>();
  const listeners = new Set<() => void>();
  let state = CONNECTED;
  let failures = 0;

  const update = () => {
    let reconnecting = false;
    let latest: Report | null = null;
    for (const report of reports) {
      if (!report.reconnecting) {
        continue;
      }
      reconnecting = true;
      if (
        report.failure &&
        (!latest || report.failureOrder > latest.failureOrder)
      ) {
        latest = report;
      }
    }
    const failure = latest?.failure ?? null;
    if (state.reconnecting === reconnecting && state.failure === failure) {
      return;
    }
    state = reconnecting ? { reconnecting, failure } : CONNECTED;
    for (const listener of listeners) {
      listener();
    }
  };

  return {
    get: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    source() {
      const report: Report = {
        reconnecting: false,
        failure: null,
        failureOrder: 0,
      };
      let cancelDelay: (() => void) | null = null;
      reports.add(report);

      const settle = () => {
        cancelDelay?.();
        cancelDelay = null;
      };

      return {
        up() {
          settle();
          report.reconnecting = false;
          report.failure = null;
          update();
        },
        down(failure) {
          if (failure) {
            report.failure = failure;
            report.failureOrder = ++failures;
          }
          if (!report.reconnecting && !cancelDelay) {
            cancelDelay = clock.setTimeout(() => {
              cancelDelay = null;
              report.reconnecting = true;
              update();
            }, INDICATOR_DELAY_MS);
          }
          update();
        },
        close() {
          settle();
          reports.delete(report);
          update();
        },
      };
    },
  };
}
