import type { ApiError } from "../api/apiError";
import { FIRST_RETRY_MS, RETRY_CAP_MS, RETRY_JITTER } from "./timings";

/** A wait before the next attempt, and the part of it a wake-up may not cut short. */
export interface Wait {
  readonly ms: number;
  readonly floor: number;
}

/**
 * The waits between attempts: doubling from FIRST_RETRY_MS to RETRY_CAP_MS,
 * each moved at random by up to RETRY_JITTER of itself, so that pages cut
 * off together do not all come back at the same moment.
 */
export class Backoff {
  private base = FIRST_RETRY_MS;
  private readonly random: () => number;

  /** `random` returns a number in [0, 1), as Math.random does. */
  constructor(random: () => number) {
    this.random = random;
  }

  /** The wait before the next attempt. */
  next(): number {
    const wait = this.base * (1 + RETRY_JITTER * (2 * this.random() - 1));
    this.base = Math.min(this.base * 2, RETRY_CAP_MS);
    return wait;
  }

  /**
   * The wait after `error`. A rate limit names the earliest time to try
   * again, which becomes the wait's floor: a wake-up does not cut it short.
   * The back-off goes on doubling beneath it.
   */
  after(error: ApiError): Wait {
    const ms = this.next();
    if (error.code !== "RATE_LIMITED") {
      return { ms, floor: 0 };
    }
    const seconds = Number(error.params.retry_after);
    const floor = Number.isFinite(seconds) ? seconds * 1000 : 0;
    return { ms: Math.max(ms, floor), floor };
  }

  /** Starts again from the first wait. */
  reset(): void {
    this.base = FIRST_RETRY_MS;
  }
}

/**
 * Failures that waiting may cure: the server, or the way to it, is down or
 * busy. Only these are retried at start-up.
 */
export function isTransient(error: ApiError): boolean {
  switch (error.code) {
    case "SERVICE_UNAVAILABLE":
    case "TIMEOUT":
    case "NETWORK_ERROR":
    case "RATE_LIMITED":
      return true;
    default:
      return false;
  }
}
