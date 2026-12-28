import type { Transport } from "@connectrpc/connect";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { createFakeClock, settle } from "../test/fakeClock";
import { driveStreams, type GameStreams } from "../test/drivenStreams";
import {
  aUser,
  createFakeServer,
  serverError,
  type FakeHandlers,
} from "../test/fakeServer";
import { ApiError } from "./apiError";
import { signOut, signOutEverywhere } from "./auth";
import { readPublishedBuild } from "./build";
import { createApi } from "./client";

const LIMIT_MS = 12_000;

afterEach(() => {
  vi.unstubAllGlobals();
});

type Outcome<T> =
  | { readonly state: "pending" }
  | { readonly state: "done"; readonly value: T }
  | { readonly state: "failed"; readonly reason: unknown };

/** What a promise has come to so far, read without waiting for it. */
function watched<T>(promise: Promise<T>) {
  let outcome: Outcome<T> = { state: "pending" };
  promise.then(
    (value) => {
      outcome = { state: "done", value };
    },
    (reason: unknown) => {
      outcome = { state: "failed", reason };
    },
  );
  return () => outcome;
}

function failureIn(outcome: Outcome<unknown>): ApiError {
  if (outcome.state !== "failed") {
    throw new Error(`the request has not failed: it is ${outcome.state}`);
  }
  expect(outcome.reason).toBeInstanceOf(ApiError);
  return outcome.reason as ApiError;
}

/** An answer a test gives when it chooses, if at all. */
function held<T>() {
  let resolve: (value: T) => void = () => undefined;
  let reject: (reason: unknown) => void = () => undefined;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

/** The clients on a fake clock, with the signal each call gave the transport. */
function setup(handlers: FakeHandlers) {
  const server = createFakeServer(handlers);
  const signals: AbortSignal[] = [];
  const keep = (signal: AbortSignal | undefined) => {
    if (signal) signals.push(signal);
  };
  const transport: Transport = {
    unary(...args) {
      keep(args[1]);
      return server.transport.unary(...args);
    },
    stream(...args) {
      keep(args[1]);
      return server.transport.stream(...args);
    },
  };
  const clock = createFakeClock();
  const onSignedOut = vi.fn();
  const onTooOld = vi.fn();
  const api = createApi({
    transport,
    build: "",
    clock,
    onSignedOut,
    onTooOld,
  });
  return { server, api, clock, signals, onSignedOut, onTooOld };
}

const silent = () => new Promise<never>(() => undefined);

describe("a unary call with no answer", () => {
  it("fails as TIMEOUT at 12 s and not before, and its signal is aborted then", async () => {
    const { server, api, clock, signals } = setup({
      user: { getMe: silent },
    });
    const outcome = watched(api.user.getMe({}));

    await clock.advance(LIMIT_MS - 1);
    expect(outcome().state).toBe("pending");
    expect(signals).toHaveLength(1);
    expect(signals[0]?.aborted).toBe(false);

    await clock.advance(1);
    const error = failureIn(outcome());
    expect(error.code).toBe("TIMEOUT");
    expect(signals[0]?.aborted).toBe(true);
    expect(server.received).toHaveLength(1);
    expect(error.traceId).toBe(server.received[0]?.traceId);
  });

  it("is limited from when it was made, whatever other calls are waiting", async () => {
    const { server, api, clock } = setup({ user: { getMe: silent } });
    const first = watched(api.user.getMe({}));
    await clock.advance(5_000);
    const second = watched(api.user.getMe({}));

    await clock.advance(LIMIT_MS - 5_000);
    expect(failureIn(first()).code).toBe("TIMEOUT");
    expect(second().state).toBe("pending");

    await clock.advance(5_000 - 1);
    expect(second().state).toBe("pending");
    await clock.advance(1);
    expect(failureIn(second()).traceId).toBe(server.received[1]?.traceId);
    expect(failureIn(second()).code).toBe("TIMEOUT");
  });
});

describe("a unary call answered before the limit", () => {
  it("succeeds, and time passing afterwards changes nothing", async () => {
    const answer = held<{ user: ReturnType<typeof aUser> }>();
    const { api, clock, signals, onSignedOut, onTooOld } = setup({
      user: { getMe: () => answer.promise },
    });
    const outcome = watched(api.user.getMe({}));
    await clock.advance(LIMIT_MS - 1);
    answer.resolve({ user: aUser() });
    await settle();

    const answered = outcome();
    expect(answered.state).toBe("done");

    await clock.advance(10 * LIMIT_MS);
    expect(outcome()).toBe(answered);
    expect(signals[0]?.aborted).toBe(false);
    expect(onSignedOut).not.toHaveBeenCalled();
    expect(onTooOld).not.toHaveBeenCalled();
  });

  it("fails with its own code when refused, and time passing changes nothing", async () => {
    const answer = held<never>();
    const { api, clock, signals } = setup({
      user: { getMe: () => answer.promise },
    });
    const outcome = watched(api.user.getMe({}));
    await clock.advance(LIMIT_MS - 1);
    answer.reject(serverError(ErrorCode.INTERNAL));
    await settle();

    const refused = outcome();
    expect(failureIn(refused).code).toBe("INTERNAL");

    await clock.advance(10 * LIMIT_MS);
    expect(outcome()).toBe(refused);
    expect(signals[0]?.aborted).toBe(false);
  });
});

describe("a caller's own signal", () => {
  it("ends a call at once when aborted during it, not as TIMEOUT", async () => {
    const { api, clock, signals } = setup({ user: { getMe: silent } });
    const caller = new AbortController();
    const outcome = watched(api.user.getMe({}, { signal: caller.signal }));
    await clock.advance(3_000);
    expect(outcome().state).toBe("pending");

    caller.abort();
    await settle();
    const error = failureIn(outcome());
    expect(error.code).not.toBe("TIMEOUT");
    expect(signals[0]?.aborted).toBe(true);

    await clock.advance(LIMIT_MS);
    expect(failureIn(outcome())).toBe(error);
  });

  it("ends a call at once when aborted beforehand, not as TIMEOUT", async () => {
    const { api } = setup({ user: { getMe: silent } });
    const caller = new AbortController();
    caller.abort();
    const outcome = watched(api.user.getMe({}, { signal: caller.signal }));

    await settle();
    expect(failureIn(outcome()).code).not.toBe("TIMEOUT");
  });
});

describe("a stream", () => {
  it("still delivers messages after more than 12 s, before the first and between two", async () => {
    const games: GameStreams = driveStreams();
    const { api, clock, signals } = setup({
      game: { watchGame: games.handler },
    });
    const stream = api.game.watchGame({ gameId: 1n, lastVersion: 0n });
    const messages = stream[Symbol.asyncIterator]();
    const heartbeat = (version: bigint) => {
      games.send({ message: { case: "heartbeat", value: { version } } });
    };

    for (const version of [1n, 2n]) {
      const next = watched(messages.next());
      await clock.advance(3 * LIMIT_MS);
      expect(next().state).toBe("pending");
      heartbeat(version);
      await settle();
      expect(next()).toMatchObject({
        state: "done",
        value: {
          done: false,
          value: { message: { case: "heartbeat", value: { version } } },
        },
      });
    }
    expect(signals[0]?.aborted ?? false).toBe(false);
  });
});

/**
 * Stands in for the browser's `fetch` with one that never answers, and
 * rejects as the browser's does when its signal is aborted.
 */
function silentFetch() {
  const signals: AbortSignal[] = [];
  const answer = held<Response>();
  vi.stubGlobal(
    "fetch",
    vi.fn((_url: string, init?: RequestInit) => {
      const signal = init?.signal;
      if (signal) {
        signals.push(signal);
        signal.addEventListener("abort", () => {
          answer.reject(new DOMException("aborted", "AbortError"));
        });
      }
      return answer.promise;
    }),
  );
  return { signals, answer };
}

describe.each([
  ["signOut", signOut],
  ["signOutEverywhere", signOutEverywhere],
] as const)("%s on a clock", (_name, end) => {
  it("fails as TIMEOUT at 12 s and not before, and aborts the request", async () => {
    const { signals } = silentFetch();
    const clock = createFakeClock();
    const outcome = watched(end(clock));

    await clock.advance(LIMIT_MS - 1);
    expect(outcome().state).toBe("pending");
    expect(signals).toHaveLength(1);
    expect(signals[0]?.aborted).toBe(false);

    await clock.advance(1);
    expect(failureIn(outcome()).code).toBe("TIMEOUT");
    expect(signals[0]?.aborted).toBe(true);
  });

  it("fails as NETWORK_ERROR when fetch rejects before the limit", async () => {
    const { answer } = silentFetch();
    const clock = createFakeClock();
    const outcome = watched(end(clock));
    await clock.advance(LIMIT_MS - 1);

    answer.reject(new TypeError("Failed to fetch"));
    await settle();
    const error = failureIn(outcome());
    expect(error.code).toBe("NETWORK_ERROR");

    await clock.advance(LIMIT_MS);
    expect(failureIn(outcome())).toBe(error);
  });
});

describe("readPublishedBuild on a clock", () => {
  it("resolves to null at 12 s and not before when there is no answer", async () => {
    const { signals } = silentFetch();
    const clock = createFakeClock();
    const outcome = watched(readPublishedBuild(clock));

    await clock.advance(LIMIT_MS - 1);
    expect(outcome().state).toBe("pending");

    await clock.advance(1);
    expect(outcome()).toEqual({ state: "done", value: null });
    expect(signals[0]?.aborted).toBe(true);
  });

  it("resolves to null at 12 s when the headers came but the body never finishes", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: string, init?: RequestInit) => {
        const body = new ReadableStream<Uint8Array>({
          start(controller) {
            // A whole id is there, so only the body's end is missing.
            controller.enqueue(
              new TextEncoder().encode(
                '<meta name="nommie-build" content="0123456789ab">',
              ),
            );
            init?.signal?.addEventListener("abort", () => {
              controller.error(new DOMException("aborted", "AbortError"));
            });
          },
        });
        return Promise.resolve(new Response(body, { status: 200 }));
      }),
    );
    const clock = createFakeClock();
    const outcome = watched(readPublishedBuild(clock));

    await clock.advance(LIMIT_MS - 1);
    expect(outcome().state).toBe("pending");

    await clock.advance(1);
    expect(outcome()).toEqual({ state: "done", value: null });
  });
});
