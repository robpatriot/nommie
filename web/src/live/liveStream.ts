import { ApiError, toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import { Backoff, type Wait } from "./backoff";
import type { Clock } from "./clock";
import type { Connectivity } from "./connectivity";
import { pause } from "./pause";
import {
  FIRST_MESSAGE_LIMIT_MS,
  SILENCE_LIMIT_MS,
  WAKE_SILENCE_LIMIT_MS,
} from "./timings";
import type { Wake } from "./wake";

/** What a live object needs besides the API: all of it replaced in tests. */
export interface LiveDeps {
  readonly clock: Clock;
  /** A number in [0, 1), as Math.random returns, for the back-off's jitter. */
  readonly random: () => number;
  readonly wake: Wake;
  readonly connectivity: Connectivity;
  /**
   * Called when a stream delivers its first message on any attempt after
   * its first: it has reconnected, perhaps to a server just deployed.
   */
  readonly reconnected: () => void;
}

/** What to do after a message. */
export type Receipt =
  /** Go on reading. */
  | "keep"
  /** Close this stream and open another at once: something was missed. */
  | "reopen"
  /** Close the stream for good. */
  | "finish";

export interface LiveStreamOptions<M> {
  /**
   * Opens the stream, from whatever its owner already holds. Called for
   * every attempt, so each asks for what was missed since the last.
   */
  readonly open: (signal: AbortSignal) => AsyncIterable<M>;
  readonly receive: (message: M) => Receipt;
  /**
   * Called with a failure before it is retried. Returns true for one that
   * waiting cannot cure, which closes the stream for good.
   */
  readonly isFinal: (error: ApiError) => boolean;
}

export interface LiveStream {
  /** Closes the stream and stops every retry. */
  readonly close: () => void;
}

type Outcome =
  | { readonly kind: "reopen" | "finish" }
  | { readonly kind: "ended"; readonly delivered: boolean }
  | { readonly kind: "failed"; readonly error: ApiError }
  | { readonly kind: "silent"; readonly error: ApiError };

/**
 * Keeps one stream open for as long as its owner wants it, whatever happens
 * to the network or the server. The page, not the browser, decides a
 * stream is dead: one that has delivered nothing for FIRST_MESSAGE_LIMIT_MS
 * after it opened, or nothing for SILENCE_LIMIT_MS since its last message,
 * is torn down. A wake-up tears down one silent for WAKE_SILENCE_LIMIT_MS.
 * There is no state in which it gives up, short of `isFinal` or `close`.
 *
 * - A stream torn down for silence is opened again at once, and the
 *   back-off is left as it was: the silence was itself the wait, no shorter
 *   than the back-off's cap, so there is no tight loop to guard against.
 * - A stream the server ends cleanly is opened again at once: the server
 *   is stopping, or the stream's session has ended. For the second, the new
 *   request carries the cookie the browser holds by then: refused, the
 *   person is signed out; accepted, the page carries on. One that ended before its first message is retried after
 *   the back-off instead, so a server closing every stream at once cannot
 *   cause a tight loop.
 * - After a failure it waits by the back-off, which starts again only when
 *   a new stream delivers its first message.
 * - Its state is reported to `connectivity` for the indicator.
 * - The first message of every attempt after the first is reported to
 *   `reconnected`.
 */
export function startLiveStream<M>(
  options: LiveStreamOptions<M>,
  deps: LiveDeps,
): LiveStream {
  const stop = new AbortController();
  const source = deps.connectivity.source();
  const backoff = new Backoff(deps.random);
  // Read through a function: `close` changes it while `run` awaits.
  const stopped = () => stop.signal.aborted;

  const run = async () => {
    source.down();
    let attempts = 0;
    while (!stopped()) {
      attempts += 1;
      const reconnect = attempts > 1;
      const outcome = await attempt(options, deps, stop.signal, () => {
        backoff.reset();
        source.up();
        if (reconnect) {
          deps.reconnected();
        }
      });
      if (stopped() || outcome.kind === "finish") {
        return;
      }
      let wait: Wait = { ms: 0, floor: 0 };
      if (outcome.kind === "silent") {
        source.down(outcome.error);
      } else if (outcome.kind === "failed") {
        if (options.isFinal(outcome.error)) {
          return;
        }
        source.down(outcome.error);
        wait = backoff.after(outcome.error);
      } else {
        source.down();
        if (outcome.kind === "ended" && !outcome.delivered) {
          wait = { ms: backoff.next(), floor: 0 };
        }
      }
      if (wait.ms > 0) {
        await pause(deps.clock, deps.wake, wait.ms, stop.signal, wait.floor);
      }
    }
  };

  void run().finally(() => {
    source.close();
  });

  return {
    close: () => {
      stop.abort();
    },
  };
}

/** Opens the stream once and reads it until it ends, fails or is left. */
async function attempt<M>(
  options: LiveStreamOptions<M>,
  { clock, wake }: Pick<LiveDeps, "clock" | "wake">,
  stop: AbortSignal,
  onFirstMessage: () => void,
): Promise<Outcome> {
  const controller = new AbortController();
  const abort = () => {
    controller.abort();
  };
  stop.addEventListener("abort", abort);

  // Set by a callback, so an object: a plain variable would read as never set.
  const silence = { fired: false };
  const giveUp = () => {
    silence.fired = true;
    controller.abort();
  };
  let cancelSilence: () => void = () => undefined;
  let heardAt = 0;
  const listen = (limitMs: number) => {
    heardAt = clock.now();
    cancelSilence();
    cancelSilence = clock.setTimeout(giveUp, limitMs);
  };
  // A timer may stand still while the device sleeps, so on waking the
  // silence is measured by the time of day.
  const unsubscribeWake = wake.subscribe(() => {
    if (clock.now() - heardAt >= WAKE_SILENCE_LIMIT_MS) {
      giveUp();
    }
  });

  let delivered = false;
  try {
    listen(FIRST_MESSAGE_LIMIT_MS);
    for await (const message of options.open(controller.signal)) {
      listen(SILENCE_LIMIT_MS);
      if (!delivered) {
        delivered = true;
        onFirstMessage();
      }
      const receipt = options.receive(message);
      if (receipt !== "keep") {
        return { kind: receipt };
      }
    }
    return { kind: "ended", delivered };
  } catch (reason) {
    const error = toApiError(reason, newTraceId());
    if (silence.fired) {
      // The network failed without saying so.
      return {
        kind: "silent",
        error: new ApiError("NETWORK_ERROR", {}, error.traceId),
      };
    }
    return { kind: "failed", error };
  } finally {
    cancelSilence();
    unsubscribeWake();
    stop.removeEventListener("abort", abort);
    controller.abort();
  }
}
