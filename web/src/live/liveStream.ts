import { ApiError, toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import { Backoff, type Wait } from "./backoff";
import type { Clock } from "./clock";
import type { Connectivity } from "./connectivity";
import { pause } from "./pause";
import { SILENCE_LIMIT_MS } from "./timings";
import type { Wake } from "./wake";

/** What a live object needs besides the API: all of it replaced in tests. */
export interface LiveDeps {
  readonly clock: Clock;
  /** A number in [0, 1), as Math.random returns, for the back-off's jitter. */
  readonly random: () => number;
  readonly wake: Wake;
  readonly connectivity: Connectivity;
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
  | { readonly kind: "failed"; readonly error: ApiError };

/**
 * Keeps one stream open for as long as its owner wants it, whatever happens
 * to the network or the server. The page, not the browser, decides a
 * stream is dead: one silent for SILENCE_LIMIT_MS is torn down. There is no
 * state in which it gives up, short of `isFinal` or `close`.
 *
 * - A stream the server ends cleanly is opened again at once: the server
 *   is stopping. One that ended before its first message is retried after
 *   the back-off instead, so a server closing every stream at once cannot
 *   cause a tight loop.
 * - After a failure it waits by the back-off, which starts again only when
 *   a new stream delivers its first message.
 * - Its state is reported to `connectivity` for the indicator.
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
    while (!stopped()) {
      const outcome = await attempt(options, deps.clock, stop.signal, () => {
        backoff.reset();
        source.up();
      });
      if (stopped() || outcome.kind === "finish") {
        return;
      }
      let wait: Wait = { ms: 0, floor: 0 };
      if (outcome.kind === "failed") {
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
  clock: Clock,
  stop: AbortSignal,
  onFirstMessage: () => void,
): Promise<Outcome> {
  const controller = new AbortController();
  const abort = () => {
    controller.abort();
  };
  stop.addEventListener("abort", abort);

  // Set by the timer, so an object: a plain variable would read as never set.
  const silence = { fired: false };
  let cancelSilence: () => void = () => undefined;
  const listen = () => {
    cancelSilence();
    cancelSilence = clock.setTimeout(() => {
      silence.fired = true;
      controller.abort();
    }, SILENCE_LIMIT_MS);
  };

  let delivered = false;
  try {
    listen();
    for await (const message of options.open(controller.signal)) {
      listen();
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
    // Torn down for silence: the network failed without saying so.
    return {
      kind: "failed",
      error: silence.fired
        ? new ApiError("NETWORK_ERROR", {}, error.traceId)
        : error,
    };
  } finally {
    cancelSilence();
    stop.removeEventListener("abort", abort);
    controller.abort();
  }
}
