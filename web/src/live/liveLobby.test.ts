import { afterEach, describe, expect, it, vi } from "vitest";
import { createApi } from "../api/client";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { createFakeClock, createFakeWake } from "../test/fakeClock";
import { driveStreams, type LobbyStreams } from "../test/drivenStreams";
import { createFakeServer, serverError } from "../test/fakeServer";
import { createConnectivity } from "./connectivity";
import { watchLobby, type LiveLobby } from "./liveLobby";
import { createLobby } from "./lobby";
import { FIRST_RETRY_MS, INDICATOR_DELAY_MS, RETRY_CAP_MS } from "./timings";

let open: LiveLobby[] = [];
afterEach(() => {
  for (const lobby of open) {
    lobby.close();
  }
  open = [];
});

function deps() {
  const clock = createFakeClock();
  return {
    clock,
    wake: createFakeWake(),
    random: () => 0.5,
    connectivity: createConnectivity(clock),
    reconnected: () => undefined,
  };
}

/** The lobby watched over the fake server, with every timer on a fake clock. */
function setup() {
  const streams: LobbyStreams = driveStreams();
  const server = createFakeServer({ lobby: { watchLobby: streams.handler } });
  const onSignedOut = vi.fn();
  const api = createApi({
    transport: server.transport,
    build: "",
    onSignedOut,
    onTooOld: vi.fn(),
  });
  const d = deps();
  const lobby = watchLobby(api, d);
  open.push(lobby);
  return {
    ...d,
    streams,
    server,
    lobby,
    onSignedOut,
    /** The last_token of each stream opened, oldest first. */
    tokensAsked: () => streams.requests.map((r) => r.lastToken),
    lists(
      token: string,
      games: { mine?: bigint[]; join?: bigint[]; watch?: bigint[] } = {},
    ) {
      streams.send({
        message: {
          case: "lists",
          value: {
            token,
            myGames: (games.mine ?? []).map((gameId) => ({ gameId })),
            gamesToJoin: (games.join ?? []).map((gameId) => ({ gameId })),
            gamesToWatch: (games.watch ?? []).map((gameId) => ({ gameId })),
          },
        },
      });
    },
    heartbeat(token: string) {
      streams.send({ message: { case: "heartbeat", value: { token } } });
    },
  };
}

async function live(token = "a") {
  const s = setup();
  await s.clock.advance(0);
  s.lists(token, { mine: [1n], join: [2n, 3n], watch: [4n] });
  await s.clock.advance(0);
  return s;
}

const ids = (games: readonly { gameId: bigint }[] | undefined) =>
  games?.map((game) => game.gameId);

describe("the lobby's lists", () => {
  it("are none until the first message, and the stream asks for everything", async () => {
    const s = setup();
    await s.clock.advance(0);
    expect(s.lobby.get()).toBeNull();
    expect(s.tokensAsked()).toEqual([""]);
  });

  it("are replaced, all three together, by each lists message", async () => {
    const s = await live("a");
    expect(ids(s.lobby.get()?.myGames)).toEqual([1n]);
    expect(ids(s.lobby.get()?.gamesToJoin)).toEqual([2n, 3n]);
    expect(ids(s.lobby.get()?.gamesToWatch)).toEqual([4n]);

    s.lists("b", { join: [5n] });
    await s.clock.advance(0);
    expect(ids(s.lobby.get()?.myGames)).toEqual([]);
    expect(ids(s.lobby.get()?.gamesToJoin)).toEqual([5n]);
    expect(ids(s.lobby.get()?.gamesToWatch)).toEqual([]);
  });

  it("tell each subscriber of each lists message, until it unsubscribes", async () => {
    const s = await live("a");
    const listener = vi.fn();
    const unsubscribe = s.lobby.subscribe(listener);
    s.lists("b");
    await s.clock.advance(0);
    expect(listener).toHaveBeenCalledTimes(1);
    unsubscribe();
    s.lists("c");
    await s.clock.advance(0);
    expect(listener).toHaveBeenCalledTimes(1);
  });
});

describe("a heartbeat", () => {
  it("of the token held keeps the stream", async () => {
    const s = await live("a");
    s.heartbeat("a");
    await s.clock.advance(0);
    expect(s.tokensAsked()).toEqual([""]);
    expect(s.streams.open()).toBe(1);
  });

  it("of another token closes the stream and opens another at once, sent the token held", async () => {
    const s = await live("a");
    s.heartbeat("zzz");
    await s.clock.advance(0);
    expect(s.tokensAsked()).toEqual(["", "a"]);
  });

  it("changes nothing of the lists held", async () => {
    const s = await live("a");
    s.heartbeat("zzz");
    await s.clock.advance(0);
    expect(ids(s.lobby.get()?.gamesToJoin)).toEqual([2n, 3n]);
  });
});

describe("a stream that failed", () => {
  it("is opened again, sent the token held", async () => {
    const s = await live("a");
    s.lists("b");
    await s.clock.advance(0);
    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(FIRST_RETRY_MS);
    expect(s.tokensAsked()).toEqual(["", "b"]);
  });

  it("is opened again however often it fails, never giving up", async () => {
    const s = await live("a");
    for (let i = 0; i < 5; i++) {
      const before = s.streams.requests.length;
      s.streams.fail(serverError(ErrorCode.INTERNAL));
      await s.clock.advance(RETRY_CAP_MS * 2);
      expect(s.streams.requests.length).toBeGreaterThan(before);
    }
  });

  it("is not retried for UNAUTHENTICATED, which the session handles", async () => {
    const s = await live("a");
    s.streams.fail(serverError(ErrorCode.UNAUTHENTICATED));
    await s.clock.advance(60_000);
    expect(s.streams.requests).toHaveLength(1);
    expect(s.onSignedOut).toHaveBeenCalled();
  });

  it("reports to the indicator after its delay, and not before", async () => {
    const s = await live("a");
    s.server.offline = true;
    s.server.dropStreams();
    await s.clock.advance(INDICATOR_DELAY_MS - 1);
    expect(s.connectivity.get().reconnecting).toBe(false);
    await s.clock.advance(1);
    expect(s.connectivity.get().reconnecting).toBe(true);
  });

  it("keeps the lists it held while it retries", async () => {
    const s = await live("a");
    s.streams.fail(serverError(ErrorCode.SERVICE_UNAVAILABLE));
    await s.clock.advance(0);
    expect(ids(s.lobby.get()?.gamesToJoin)).toEqual([2n, 3n]);
  });
});

describe("a stream the server ends cleanly", () => {
  it("is opened again at once, sent the token held", async () => {
    const s = await live("a");
    s.streams.end();
    await s.clock.advance(0);
    expect(s.tokensAsked()).toEqual(["", "a"]);
  });
});

describe("closing", () => {
  it("closes the stream and opens no other", async () => {
    const s = await live("a");
    s.lobby.close();
    await s.clock.advance(60_000);
    expect(s.streams.open()).toBe(0);
    expect(s.streams.requests).toHaveLength(1);
  });
});

describe("the lobby holder", () => {
  function holder() {
    const streams: LobbyStreams = driveStreams();
    const server = createFakeServer({ lobby: { watchLobby: streams.handler } });
    const api = createApi({
      transport: server.transport,
      build: "",
      onSignedOut: vi.fn(),
      onTooOld: vi.fn(),
    });
    const d = deps();
    const lobby = createLobby(api, d);
    return { ...d, streams, lobby };
  }

  it("opens no stream until it is taken, and holds no lists", async () => {
    const h = holder();
    await h.clock.advance(0);
    expect(h.streams.requests).toHaveLength(0);
    expect(h.lobby.get()).toBeNull();
  });

  it("opens one stream however many take it", async () => {
    const h = holder();
    h.lobby.take();
    h.lobby.take();
    await h.clock.advance(0);
    expect(h.streams.requests).toHaveLength(1);
  });

  it("keeps one stream when a release is followed by a take at once", async () => {
    const h = holder();
    h.lobby.take();
    await h.clock.advance(0);
    h.lobby.release();
    h.lobby.take();
    await h.clock.advance(0);
    expect(h.streams.requests).toHaveLength(1);
    expect(h.streams.open()).toBe(1);
  });

  it("closes the stream once nothing holds it, and forgets the lists", async () => {
    const h = holder();
    h.lobby.take();
    await h.clock.advance(0);
    h.streams.send({
      message: {
        case: "lists",
        value: { token: "a", myGames: [{ gameId: 1n }] },
      },
    });
    await h.clock.advance(0);
    expect(ids(h.lobby.get()?.myGames)).toEqual([1n]);

    h.lobby.release();
    await h.clock.advance(0);
    expect(h.streams.open()).toBe(0);
    expect(h.lobby.get()).toBeNull();
  });

  it("opens a new stream with an empty token when taken again", async () => {
    const h = holder();
    h.lobby.take();
    await h.clock.advance(0);
    h.streams.send({ message: { case: "lists", value: { token: "a" } } });
    await h.clock.advance(0);
    h.lobby.release();
    await h.clock.advance(0);

    h.lobby.take();
    await h.clock.advance(0);
    expect(h.streams.requests.map((r) => r.lastToken)).toEqual(["", ""]);
  });

  it("keeps the stream while another holder remains", async () => {
    const h = holder();
    h.lobby.take();
    h.lobby.take();
    await h.clock.advance(0);
    h.lobby.release();
    await h.clock.advance(0);
    expect(h.streams.open()).toBe(1);
  });

  it("tells subscribers when lists arrive and when it lets them go", async () => {
    const h = holder();
    const listener = vi.fn();
    h.lobby.subscribe(listener);
    h.lobby.take();
    await h.clock.advance(0);
    h.streams.send({ message: { case: "lists", value: { token: "a" } } });
    await h.clock.advance(0);
    expect(listener).toHaveBeenCalledTimes(1);
    h.lobby.release();
    await h.clock.advance(0);
    expect(listener).toHaveBeenCalledTimes(2);
  });
});
