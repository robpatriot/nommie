import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/apiError";
import { createApi } from "../api/client";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { createFakeClock, createFakeWake } from "../test/fakeClock";
import { driveStreams, type GameStreams } from "../test/drivenStreams";
import { createFakeServer, serverError } from "../test/fakeServer";
import { createConnectivity } from "./connectivity";
import { watchGame, type LiveGame } from "./liveGame";
import {
  FIRST_MESSAGE_LIMIT_MS,
  FIRST_RETRY_MS,
  INDICATOR_DELAY_MS,
  RETRY_CAP_MS,
  SILENCE_LIMIT_MS,
} from "./timings";

const GAME_ID = 7n;

let open: LiveGame[] = [];
afterEach(() => {
  for (const game of open) {
    game.close();
  }
  open = [];
});

/** A game watched over the fake server, with every timer on a fake clock. */
function setup({ random = () => 0.5 }: { random?: () => number } = {}) {
  const streams: GameStreams = driveStreams();
  const server = createFakeServer({ game: { watchGame: streams.handler } });
  const onSignedOut = vi.fn();
  const api = createApi({
    transport: server.transport,
    build: "",
    onSignedOut,
    onTooOld: vi.fn(),
  });
  const clock = createFakeClock();
  const wake = createFakeWake();
  const connectivity = createConnectivity(clock);
  const game = watchGame(api, GAME_ID, {
    clock,
    random,
    wake,
    connectivity,
    reconnected: () => undefined,
  });
  open.push(game);

  return {
    streams,
    server,
    clock,
    wake,
    connectivity,
    game,
    onSignedOut,
    /** The last_version of each stream opened, oldest first. */
    versionsAsked: () => streams.requests.map((r) => r.lastVersion),
    held: () => {
      const state = game.get();
      return state.status === "ready" ? state.game.version : null;
    },
    snapshot(version: bigint) {
      streams.send({
        message: { case: "snapshot", value: { gameId: GAME_ID, version } },
      });
    },
    heartbeat(version: bigint) {
      streams.send({ message: { case: "heartbeat", value: { version } } });
    },
  };
}

type Setup = ReturnType<typeof setup>;

/** Starts watching and receives a first snapshot at `version`. */
async function live(version = 3n, options?: Parameters<typeof setup>[0]) {
  const s = setup(options);
  await s.clock.advance(0);
  s.snapshot(version);
  await s.clock.advance(0);
  return s;
}

function networkDown(s: Setup) {
  s.server.offline = true;
  s.server.dropStreams();
}

describe("opening", () => {
  it("asks for the whole game, holding nothing, and shows the first snapshot", async () => {
    const s = setup();
    await s.clock.advance(0);
    expect(s.versionsAsked()).toEqual([0n]);
    expect(s.game.get().status).toBe("loading");

    s.snapshot(3n);
    await s.clock.advance(0);
    expect(s.held()).toBe(3n);
  });

  it("tells subscribers of each new snapshot", async () => {
    const s = await live(3n);
    const listener = vi.fn();
    s.game.subscribe(listener);
    s.snapshot(4n);
    await s.clock.advance(0);
    expect(listener).toHaveBeenCalledTimes(1);
  });
});

describe("snapshots", () => {
  it("replaces the game with each newer version", async () => {
    const s = await live(3n);
    s.snapshot(4n);
    s.snapshot(6n);
    await s.clock.advance(0);
    expect(s.held()).toBe(6n);
  });

  it("ignores a version it already holds or an older one", async () => {
    const s = await live(5n);
    const listener = vi.fn();
    s.game.subscribe(listener);
    s.snapshot(5n);
    s.snapshot(4n);
    await s.clock.advance(0);
    expect(s.held()).toBe(5n);
    expect(listener).not.toHaveBeenCalled();
  });
});

describe("a connection that is dead but open", () => {
  it("is torn down after the silence limit, not before, and reopened from the version held", async () => {
    const s = await live(3n);
    await s.clock.advance(SILENCE_LIMIT_MS - 1);
    expect(s.versionsAsked()).toEqual([0n]);

    await s.clock.advance(1);
    expect(s.versionsAsked()).toEqual([0n, 3n]);
  });

  it("is left open until the first-message limit when it has delivered nothing, then torn down", async () => {
    const s = setup();
    await s.clock.advance(0);
    await s.clock.advance(FIRST_MESSAGE_LIMIT_MS - 1);
    expect(s.streams.requests).toHaveLength(1);

    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(2);
    expect(s.streams.open()).toBe(1);
  });

  it("opens the next stream at once after a first-message teardown, asking for the version held", async () => {
    const s = await live(3n);
    s.streams.end();
    await s.clock.advance(0);
    expect(s.versionsAsked()).toEqual([0n, 3n]);

    await s.clock.advance(FIRST_MESSAGE_LIMIT_MS);
    expect(s.versionsAsked()).toEqual([0n, 3n, 3n]);
  });

  it("opens attempts that deliver nothing the first-message limit apart, without growing the wait", async () => {
    const s = setup();
    await s.clock.advance(0);
    for (let i = 1; i <= 5; i++) {
      await s.clock.advance(FIRST_MESSAGE_LIMIT_MS - 1);
      expect(s.streams.requests).toHaveLength(i);
      await s.clock.advance(1);
      expect(s.streams.requests).toHaveLength(i + 1);
    }
  });

  it("leaves the back-off as it was after a teardown for silence", async () => {
    const s = setup();
    await s.clock.advance(0);
    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(FIRST_RETRY_MS - 1);
    expect(s.streams.requests).toHaveLength(1);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(2);

    await s.clock.advance(FIRST_MESSAGE_LIMIT_MS - 1);
    expect(s.streams.requests).toHaveLength(2);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(3);

    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(2 * FIRST_RETRY_MS - 1);
    expect(s.streams.requests).toHaveLength(3);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(4);
  });

  it("keeps an attempt whose first message arrives just inside the first-message limit", async () => {
    const s = setup();
    await s.clock.advance(0);
    await s.clock.advance(FIRST_MESSAGE_LIMIT_MS - 1);
    s.snapshot(3n);
    await s.clock.advance(0);
    expect(s.streams.requests).toHaveLength(1);

    await s.clock.advance(SILENCE_LIMIT_MS - 1);
    expect(s.streams.requests).toHaveLength(1);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(2);
  });

  it("reports a first-message teardown as a network failure", async () => {
    const s = setup();
    await s.clock.advance(FIRST_MESSAGE_LIMIT_MS);
    expect(s.streams.requests).toHaveLength(2);
    expect(s.connectivity.get().failure?.code).toBe("NETWORK_ERROR");
  });

  it("opens no further stream when closed while an attempt is silent", async () => {
    const s = setup();
    await s.clock.advance(0);
    await s.clock.advance(FIRST_MESSAGE_LIMIT_MS - 1);
    s.game.close();
    await s.clock.advance(10 * FIRST_MESSAGE_LIMIT_MS);
    expect(s.streams.requests).toHaveLength(1);
    expect(s.streams.open()).toBe(0);
  });

  it("is kept while heartbeats arrive", async () => {
    const s = await live(3n);
    for (let i = 0; i < 6; i++) {
      await s.clock.advance(10_000);
      s.heartbeat(3n);
    }
    await s.clock.advance(0);
    expect(s.versionsAsked()).toEqual([0n]);
    expect(s.connectivity.get().reconnecting).toBe(false);
  });

  it("reports the silence as a network failure", async () => {
    const s = await live(3n);
    await s.clock.advance(SILENCE_LIMIT_MS + INDICATOR_DELAY_MS);
    expect(s.connectivity.get().failure?.code).toBe("NETWORK_ERROR");
  });
});

describe("an update missed", () => {
  it("is fetched at once when a heartbeat is ahead of the version held", async () => {
    const s = await live(3n);
    s.heartbeat(5n);
    await s.clock.advance(0);
    expect(s.versionsAsked()).toEqual([0n, 3n]);

    s.snapshot(5n);
    await s.clock.advance(0);
    expect(s.held()).toBe(5n);
  });

  it("is asked for by the version held after any reconnect", async () => {
    const s = await live(4n);
    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(FIRST_RETRY_MS);
    expect(s.versionsAsked()).toEqual([0n, 4n]);
  });

  it("keeps the game when the new stream opens with a heartbeat", async () => {
    const s = await live(4n);
    s.streams.end();
    await s.clock.advance(0);
    s.heartbeat(4n);
    await s.clock.advance(0);
    expect(s.held()).toBe(4n);
    expect(s.versionsAsked()).toEqual([0n, 4n]);
  });
});

describe("a server that stops", () => {
  it("is reconnected to at once when it ends the stream cleanly", async () => {
    const s = await live(3n);
    s.streams.end();
    await s.clock.advance(0);
    expect(s.versionsAsked()).toEqual([0n, 3n]);
  });

  it("shows no indicator when the new stream answers in time", async () => {
    const s = await live(3n);
    s.streams.end();
    await s.clock.advance(INDICATOR_DELAY_MS - 1);
    s.heartbeat(3n);
    await s.clock.advance(INDICATOR_DELAY_MS);
    expect(s.connectivity.get().reconnecting).toBe(false);
  });

  it("is retried after the back-off when a stream ends before its first message", async () => {
    const s = await live(3n);
    s.streams.end();
    await s.clock.advance(0);
    s.streams.end();
    await s.clock.advance(FIRST_RETRY_MS - 1);
    expect(s.streams.requests).toHaveLength(2);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(3);
  });
});

describe("the back-off", () => {
  /** Fails each stream as it opens; returns when each was opened. */
  async function failEach(s: Setup, count: number) {
    const opened: number[] = [];
    for (let i = 0; i < count; i++) {
      while (s.streams.open() === 0) {
        await s.clock.advance(100);
      }
      opened.push(s.clock.now());
      s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
      await s.clock.advance(0);
    }
    return opened;
  }

  function gaps(times: number[]) {
    return times.slice(1).map((time, i) => time - (times[i] ?? 0));
  }

  it("doubles from the first wait to the cap", async () => {
    const s = setup();
    const opened = await failEach(s, 8);
    expect(gaps(opened)).toEqual([500, 1000, 2000, 4000, 8000, 10000, 10000]);
    expect(RETRY_CAP_MS).toBe(10_000);
  });

  it("starts again once a new stream delivers its first message", async () => {
    const s = setup();
    await failEach(s, 4);
    while (s.streams.open() === 0) {
      await s.clock.advance(100);
    }
    s.snapshot(1n);
    await s.clock.advance(0);
    const opened = await failEach(s, 3);
    expect(gaps(opened)).toEqual([500, 1000]);
  });

  it("keeps doubling for a stream that opens and fails at once", async () => {
    const s = setup();
    await s.clock.advance(0);
    s.streams.fail(serverError(ErrorCode.INTERNAL));
    await s.clock.advance(500);
    s.streams.fail(serverError(ErrorCode.INTERNAL));
    await s.clock.advance(999);
    expect(s.streams.requests).toHaveLength(2);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(3);
  });

  it.each([
    [0, 375],
    [0.999_999, 625],
  ])("moves each wait by up to a quarter (random %s)", async (r, wait) => {
    const s = setup({ random: () => r });
    await s.clock.advance(0);
    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(Math.floor(wait) - 1);
    expect(s.streams.requests).toHaveLength(1);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(2);
  });

  it("waits as long as a rate limit says, if that is longer", async () => {
    const s = setup();
    await s.clock.advance(0);
    s.streams.fail(serverError(ErrorCode.RATE_LIMITED, { retry_after: "7" }));
    await s.clock.advance(6_999);
    expect(s.streams.requests).toHaveLength(1);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(2);
  });

  it("retries at once when the page wakes", async () => {
    const s = setup();
    await failEach(s, 5);
    expect(s.streams.requests).toHaveLength(5);
    s.wake.fire();
    await s.clock.advance(0);
    expect(s.streams.requests).toHaveLength(6);
  });
});

describe("a long outage", () => {
  it("keeps trying without end, then resumes from the version held", async () => {
    const s = await live(3n);
    networkDown(s);
    await s.clock.advance(60 * 60_000);
    expect(s.streams.requests).toHaveLength(1);

    s.server.offline = false;
    await s.clock.advance(RETRY_CAP_MS * 1.25);
    expect(s.versionsAsked()).toEqual([0n, 3n]);
    s.snapshot(9n);
    await s.clock.advance(0);
    expect(s.held()).toBe(9n);
    expect(s.connectivity.get().reconnecting).toBe(false);
  });

  it("keeps the game it held while it is out", async () => {
    const s = await live(3n);
    networkDown(s);
    await s.clock.advance(60_000);
    expect(s.held()).toBe(3n);
  });
});

describe("the indicator", () => {
  it("shows after the delay without a live stream, and not before", async () => {
    const s = await live(3n);
    networkDown(s);
    await s.clock.advance(INDICATOR_DELAY_MS - 1);
    expect(s.connectivity.get().reconnecting).toBe(false);
    await s.clock.advance(1);
    expect(s.connectivity.get()).toEqual({
      reconnecting: true,
      failure: expect.any(ApiError) as ApiError,
    });
    expect(s.connectivity.get().failure?.code).toBe("NETWORK_ERROR");
  });

  it("shows while the first stream has not answered", async () => {
    const s = setup();
    await s.clock.advance(INDICATOR_DELAY_MS);
    expect(s.connectivity.get()).toEqual({ reconnecting: true, failure: null });
  });

  it("carries the latest failure, with its trace id", async () => {
    const s = await live(3n);
    s.streams.fail(
      serverError(
        ErrorCode.SERVICE_UNAVAILABLE,
        {},
        "11111111111111111111111111111111",
      ),
    );
    await s.clock.advance(FIRST_RETRY_MS);
    s.streams.fail(
      serverError(ErrorCode.TIMEOUT, {}, "22222222222222222222222222222222"),
    );
    await s.clock.advance(INDICATOR_DELAY_MS);
    const failure = s.connectivity.get().failure;
    expect(failure?.code).toBe("TIMEOUT");
    expect(failure?.traceId).toBe("22222222222222222222222222222222");
  });

  it("clears when a stream delivers again", async () => {
    const s = await live(3n);
    networkDown(s);
    await s.clock.advance(5_000);
    s.server.offline = false;
    s.wake.fire();
    await s.clock.advance(0);
    s.heartbeat(3n);
    await s.clock.advance(0);
    expect(s.connectivity.get()).toEqual({
      reconnecting: false,
      failure: null,
    });
  });
});

describe("ending", () => {
  it("stops at a deleted game", async () => {
    const s = await live(3n);
    s.streams.send({ message: { case: "deleted", value: {} } });
    await s.clock.advance(60_000);
    expect(s.game.get().status).toBe("deleted");
    expect(s.streams.requests).toHaveLength(1);
    expect(s.connectivity.get().reconnecting).toBe(false);
  });

  it("stops at a game that does not exist", async () => {
    const s = setup();
    await s.clock.advance(0);
    s.streams.fail(serverError(ErrorCode.GAME_NOT_FOUND));
    await s.clock.advance(60_000);
    expect(s.game.get().status).toBe("notFound");
    expect(s.streams.requests).toHaveLength(1);
    expect(s.connectivity.get().reconnecting).toBe(false);
  });

  it("stops when signed out, and the client reports it", async () => {
    const s = await live(3n);
    s.streams.fail(serverError(ErrorCode.UNAUTHENTICATED));
    await s.clock.advance(60_000);
    expect(s.onSignedOut).toHaveBeenCalledTimes(1);
    expect(s.streams.requests).toHaveLength(1);
  });

  it("does not stop for a proxy's bare unauthenticated", async () => {
    const s = await live(3n);
    s.streams.fail(new ConnectError("proxy", Code.Unauthenticated));
    await s.clock.advance(FIRST_RETRY_MS);
    expect(s.streams.requests).toHaveLength(2);
  });

  it("closes the stream and every retry when closed", async () => {
    const s = await live(3n);
    s.game.close();
    await s.clock.advance(0);
    expect(s.streams.open()).toBe(0);
    await s.clock.advance(60_000);
    expect(s.streams.requests).toHaveLength(1);
    expect(s.connectivity.get().reconnecting).toBe(false);
  });

  it("stops retrying when closed during a wait", async () => {
    const s = await live(3n);
    networkDown(s);
    await s.clock.advance(5_000);
    s.game.close();
    s.server.offline = false;
    await s.clock.advance(60_000);
    expect(s.streams.requests).toHaveLength(1);
    expect(s.connectivity.get().reconnecting).toBe(false);
  });
});

describe("a wake-up during a rate limit", () => {
  it("does not cut short the wait the server set, but ends the wait when it runs out", async () => {
    const s = setup();
    await s.clock.advance(0);
    s.streams.fail(serverError(ErrorCode.RATE_LIMITED, { retry_after: "7" }));
    await s.clock.advance(1_000);
    s.wake.fire();
    await s.clock.advance(5_999);
    expect(s.streams.requests).toHaveLength(1);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(2);
  });
});
