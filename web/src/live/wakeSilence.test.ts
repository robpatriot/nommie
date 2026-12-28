import { afterEach, describe, expect, it, vi } from "vitest";
import { createApi } from "../api/client";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { createFakeClock, createFakeWake } from "../test/fakeClock";
import { driveStreams, type GameStreams } from "../test/drivenStreams";
import { createFakeServer, serverError } from "../test/fakeServer";
import { createConnectivity } from "./connectivity";
import { watchGame, type LiveGame } from "./liveGame";
import {
  FIRST_RETRY_MS,
  INDICATOR_DELAY_MS,
  SILENCE_LIMIT_MS,
} from "./timings";
import type { Wake } from "./wake";

/** The silence at which a wake-up replaces a stream, as specified. */
const LIMIT_MS = 12_000;
const HOUR_MS = 60 * 60_000;

let open: LiveGame[] = [];
afterEach(() => {
  for (const game of open) {
    game.close();
  }
  open = [];
});

function setup() {
  const streams: GameStreams = driveStreams();
  /** The server's signal of each stream opened: aborted once it is closed. */
  const signals: AbortSignal[] = [];
  const server = createFakeServer({
    game: {
      watchGame: (request, context) => {
        signals.push(context.signal);
        return streams.handler(request, context);
      },
    },
  });
  const api = createApi({
    transport: server.transport,
    build: "",
    onSignedOut: vi.fn(),
    onTooOld: vi.fn(),
  });
  const clock = createFakeClock();
  const fakeWake = createFakeWake();
  const listening = new Set<symbol>();
  const wake: Wake = {
    subscribe(listener) {
      const key = Symbol();
      listening.add(key);
      const unsubscribe = fakeWake.subscribe(listener);
      return () => {
        listening.delete(key);
        unsubscribe();
      };
    },
  };
  const connectivity = createConnectivity(clock);
  const reconnected = vi.fn();
  const game = watchGame(api, 7n, {
    clock,
    random: () => 0.5,
    wake,
    connectivity,
    reconnected,
  });
  open.push(game);

  return {
    streams,
    signals,
    server,
    clock,
    connectivity,
    reconnected,
    game,
    listeners: () => listening.size,
    /** A wake-up, and the work it starts, with no time passing. */
    async wakeUp() {
      fakeWake.fire();
      await clock.advance(0);
    },
    fire: fakeWake.fire,
    versionsAsked: () => streams.requests.map((r) => r.lastVersion),
    held: () => {
      const state = game.get();
      return state.status === "ready" ? state.game.version : null;
    },
    async snapshot(version: bigint) {
      streams.send({
        message: { case: "snapshot", value: { gameId: 7n, version } },
      });
      await clock.advance(0);
    },
    async heartbeat(version: bigint) {
      streams.send({ message: { case: "heartbeat", value: { version } } });
      await clock.advance(0);
    },
  };
}

type Setup = ReturnType<typeof setup>;

/** Starts watching and receives a first snapshot at version 3. */
async function live() {
  const s = setup();
  await s.clock.advance(0);
  await s.snapshot(3n);
  return s;
}

/** The stream opened first is closed, and one other is open in its place. */
function expectReplaced(s: Setup, versions: bigint[]) {
  expect(s.versionsAsked()).toEqual(versions);
  expect(s.signals.at(-2)?.aborted).toBe(true);
  expect(s.signals.at(-1)?.aborted).toBe(false);
  expect(s.streams.open()).toBe(1);
}

function expectUntouched(s: Setup, count = 1) {
  expect(s.streams.requests).toHaveLength(count);
  expect(s.signals.at(-1)?.aborted).toBe(false);
  expect(s.streams.open()).toBe(1);
}

describe("a wake-up and a silent stream", () => {
  it("leaves a stream silent for just under 12 s alone, and it still delivers", async () => {
    const s = await live();
    await s.clock.advance(LIMIT_MS - 1);
    await s.wakeUp();
    expectUntouched(s);

    await s.snapshot(4n);
    expect(s.held()).toBe(4n);
  });

  it("replaces a stream silent for 12 s at once, from the version held", async () => {
    const s = await live();
    await s.snapshot(5n);
    await s.clock.advance(LIMIT_MS);
    expectUntouched(s);

    await s.wakeUp();
    expectReplaced(s, [0n, 5n]);
  });

  it("replaces a stream silent for longer than 12 s", async () => {
    const s = await live();
    await s.clock.advance(LIMIT_MS + 5_000);
    await s.wakeUp();
    expectReplaced(s, [0n, 3n]);
  });
});

describe("what the silence is counted from", () => {
  it.each([
    ["a heartbeat", (s: Setup) => s.heartbeat(3n)],
    ["a newer snapshot", (s: Setup) => s.snapshot(4n)],
    ["a snapshot already held", (s: Setup) => s.snapshot(3n)],
  ])("starts again at %s", async (_, deliver) => {
    const s = await live();
    await s.clock.advance(8_000);
    await deliver(s);
    await s.clock.advance(LIMIT_MS - 1);
    await s.wakeUp();
    expectUntouched(s);

    await s.clock.advance(1);
    await s.wakeUp();
    expect(s.streams.requests).toHaveLength(2);
    expect(s.signals[0]?.aborted).toBe(true);
  });
});

describe("a device that slept", () => {
  it("has its stream replaced at once on waking, with no timer having run", async () => {
    const s = await live();
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    expectReplaced(s, [0n, 3n]);
  });

  it("counts time asleep and time awake together", async () => {
    const s = await live();
    await s.clock.advance(5_000);
    s.clock.sleep(LIMIT_MS - 5_000 - 1);
    await s.wakeUp();
    expectUntouched(s);

    s.clock.sleep(1);
    await s.wakeUp();
    expectReplaced(s, [0n, 3n]);
  });

  it("changes nothing without a wake-up: the 25 s limit applies in time awake", async () => {
    const s = await live();
    await s.clock.advance(10_000);
    s.clock.sleep(HOUR_MS);
    await s.clock.advance(0);
    expectUntouched(s);

    await s.clock.advance(SILENCE_LIMIT_MS - 10_000 - 1);
    expectUntouched(s);
    await s.clock.advance(1);
    expectReplaced(s, [0n, 3n]);
  });

  it("has a stream with no message yet replaced on waking", async () => {
    const s = setup();
    await s.clock.advance(0);
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    expectReplaced(s, [0n, 0n]);
  });

  it("has a later stream with no message yet replaced on waking, from the version held", async () => {
    const s = await live();
    s.streams.end();
    await s.clock.advance(0);
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    expectReplaced(s, [0n, 3n, 3n]);
  });

  it("counts a stream with no message yet from when it was opened", async () => {
    const s = setup();
    await s.clock.advance(0);
    s.clock.sleep(LIMIT_MS - 1);
    await s.wakeUp();
    expectUntouched(s);

    s.clock.sleep(1);
    await s.wakeUp();
    expectReplaced(s, [0n, 0n]);
  });
});

describe("wake-ups that follow one another", () => {
  it.each([
    ["in the same turn", false],
    ["one after the other", true],
  ])("open one new stream when two arrive %s", async (_, apart) => {
    const s = await live();
    s.clock.sleep(HOUR_MS);
    s.fire();
    if (apart) {
      await s.clock.advance(0);
    }
    await s.wakeUp();
    expectReplaced(s, [0n, 3n]);
  });

  it("leave the new stream alone until it has been silent for 12 s", async () => {
    const s = await live();
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();

    await s.clock.advance(LIMIT_MS - 1);
    await s.wakeUp();
    expectUntouched(s, 2);
    await s.snapshot(4n);
    expect(s.held()).toBe(4n);
  });
});

describe("a stream closed by its owner", () => {
  async function expectNothingLeft(s: Setup, opened: number) {
    await s.clock.advance(0);
    expect(s.listeners()).toBe(0);
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    await s.clock.advance(HOUR_MS);
    expect(s.streams.requests).toHaveLength(opened);
    expect(s.streams.open()).toBe(0);
    expect(s.listeners()).toBe(0);
  }

  it("leaves no wake listener and opens nothing", async () => {
    const s = await live();
    s.game.close();
    await expectNothingLeft(s, 1);
  });

  it("opens nothing for a wake-up in the same turn as the close", async () => {
    const s = await live();
    s.clock.sleep(HOUR_MS);
    s.game.close();
    s.fire();
    await expectNothingLeft(s, 1);
  });

  it("leaves no wake listener after wake-ups have replaced its stream", async () => {
    const s = await live();
    for (let i = 0; i < 3; i++) {
      s.clock.sleep(HOUR_MS);
      await s.wakeUp();
    }
    expect(s.streams.requests).toHaveLength(4);
    s.game.close();
    await expectNothingLeft(s, 4);
  });

  it("leaves no wake listener when closed during a retry wait", async () => {
    const s = await live();
    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(0);
    s.game.close();
    await expectNothingLeft(s, 1);
  });
});

describe("the indicator after a wake-up replaces a stream", () => {
  /** Whether the indicator has shown at any time since the call. */
  function watchIndicator(s: Setup) {
    const seen = { shown: false };
    s.connectivity.subscribe(() => {
      seen.shown ||= s.connectivity.get().reconnecting;
    });
    return seen;
  }

  it("does not show when the first message comes within 2 s", async () => {
    const s = await live();
    const indicator = watchIndicator(s);
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    await s.clock.advance(INDICATOR_DELAY_MS - 1);
    expect(s.reconnected).not.toHaveBeenCalled();

    await s.heartbeat(3n);
    expect(s.reconnected).toHaveBeenCalledTimes(1);
    await s.clock.advance(INDICATOR_DELAY_MS);
    await s.heartbeat(3n);
    expect(indicator.shown).toBe(false);
    expect(s.reconnected).toHaveBeenCalledTimes(1);
  });

  it("shows when the first message takes longer, until it comes", async () => {
    const s = await live();
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    await s.clock.advance(INDICATOR_DELAY_MS);
    expect(s.connectivity.get().reconnecting).toBe(true);
    expect(s.reconnected).not.toHaveBeenCalled();

    await s.heartbeat(3n);
    expect(s.connectivity.get().reconnecting).toBe(false);
    expect(s.reconnected).toHaveBeenCalledTimes(1);
  });
});

describe("the back-off after a wake-up has replaced a stream", () => {
  /** Fails the open stream and expects the next one exactly `wait` later. */
  async function failAndExpectWait(s: Setup, wait: number) {
    const opened = s.streams.requests.length;
    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(wait - 1);
    expect(s.streams.requests).toHaveLength(opened);
    await s.clock.advance(1);
    expect(s.streams.requests).toHaveLength(opened + 1);
  }

  it("gives the first wait when nothing had failed", async () => {
    const s = await live();
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    await failAndExpectWait(s, FIRST_RETRY_MS);
  });

  it("carries on from the waits already given", async () => {
    const s = setup();
    await s.clock.advance(0);
    await failAndExpectWait(s, FIRST_RETRY_MS);
    await failAndExpectWait(s, 2 * FIRST_RETRY_MS);

    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    expect(s.streams.requests).toHaveLength(4);
    await failAndExpectWait(s, 4 * FIRST_RETRY_MS);
    await failAndExpectWait(s, 8 * FIRST_RETRY_MS);
  });

  it("is waited in full when the new attempt fails with no network", async () => {
    const s = await live();
    s.server.offline = true;
    s.clock.sleep(HOUR_MS);
    await s.wakeUp();
    s.server.offline = false;

    await s.clock.advance(FIRST_RETRY_MS - 1);
    expect(s.streams.requests).toHaveLength(1);
    await s.clock.advance(1);
    expect(s.versionsAsked()).toEqual([0n, 3n]);
  });
});

describe("a time of day moved backwards", () => {
  it("leaves the stream alone on a wake-up, and the 25 s limit still works", async () => {
    const s = await live();
    await s.clock.advance(15_000);
    s.clock.sleep(-HOUR_MS);
    await s.wakeUp();
    expectUntouched(s);

    await s.clock.advance(SILENCE_LIMIT_MS - 15_000 - 1);
    await s.wakeUp();
    expectUntouched(s);
    await s.clock.advance(1);
    expectReplaced(s, [0n, 3n]);
  });
});
