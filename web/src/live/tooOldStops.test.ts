import { afterEach, describe, expect, it, vi } from "vitest";
import { createApi } from "../api/client";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  driveStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { createFakeClock, createFakeWake } from "../test/fakeClock";
import { createFakeServer, serverError } from "../test/fakeServer";
import { createConnectivity } from "./connectivity";
import { watchGame } from "./liveGame";
import { watchLobby } from "./liveLobby";
import { createLiveUser } from "./liveUser";
import { createRetried } from "./retried";
import { RETRY_CAP_MS } from "./timings";

const closers: (() => void)[] = [];
afterEach(() => {
  for (const close of closers.splice(0)) {
    close();
  }
});

function parts(server: ReturnType<typeof createFakeServer>) {
  const onTooOld = vi.fn();
  const api = createApi({
    transport: server.transport,
    build: "",
    onSignedOut: vi.fn(),
    onTooOld,
  });
  const clock = createFakeClock();
  const wake = createFakeWake();
  const deps = {
    clock,
    wake,
    random: () => 0.5,
    connectivity: createConnectivity(clock),
    reconnected: () => undefined,
  };
  /** Lets time pass far beyond the back-off's cap, with wake-ups. */
  const letTimePass = async () => {
    for (let i = 0; i < 3; i++) {
      await clock.advance(RETRY_CAP_MS * 2);
      wake.fire();
      await clock.advance(0);
    }
  };
  return { api, deps, clock, onTooOld, letTimePass };
}

describe("a paged list's retries", () => {
  function setup(code: ErrorCode) {
    let calls = 0;
    const server = createFakeServer({
      user: {
        getMe: () => {
          calls++;
          throw serverError(code);
        },
      },
    });
    const p = parts(server);
    const retried = createRetried(p.deps);
    return { ...p, retried, calls: () => calls };
  }

  it("stop for CLIENT_TOO_OLD: null, and no second call", async () => {
    const s = setup(ErrorCode.CLIENT_TOO_OLD);
    const result = s.retried(
      () => s.api.user.getMe({}),
      new AbortController().signal,
    );
    await s.letTimePass();
    expect(await result).toBeNull();
    expect(s.calls()).toBe(1);
    expect(s.onTooOld).toHaveBeenCalled();
  });

  it("go on for another failure, so that the case above is not vacuous", async () => {
    const s = setup(ErrorCode.SERVICE_UNAVAILABLE);
    const stop = new AbortController();
    const result = s.retried(() => s.api.user.getMe({}), stop.signal);
    await s.letTimePass();
    expect(s.calls()).toBeGreaterThan(1);
    stop.abort();
    await result;
  });
});

describe("a stream's reopening", () => {
  it("stops for CLIENT_TOO_OLD on the user stream", async () => {
    const streams: UserStreams = driveStreams();
    const s = parts(createFakeServer({ user: { watchUser: streams.handler } }));
    const user = createLiveUser(s.api, s.deps, () => undefined);
    closers.push(() => {
      user.close();
    });
    user.open();
    await s.clock.advance(0);
    streams.fail(serverError(ErrorCode.CLIENT_TOO_OLD));
    await s.letTimePass();
    expect(streams.requests).toHaveLength(1);
    expect(s.onTooOld).toHaveBeenCalled();
  });

  it("stops for CLIENT_TOO_OLD on the lobby stream", async () => {
    const streams: LobbyStreams = driveStreams();
    const s = parts(
      createFakeServer({ lobby: { watchLobby: streams.handler } }),
    );
    const lobby = watchLobby(s.api, s.deps);
    closers.push(() => {
      lobby.close();
    });
    await s.clock.advance(0);
    streams.fail(serverError(ErrorCode.CLIENT_TOO_OLD));
    await s.letTimePass();
    expect(streams.requests).toHaveLength(1);
    expect(s.onTooOld).toHaveBeenCalled();
  });

  it("stops for CLIENT_TOO_OLD on the game stream", async () => {
    const streams: GameStreams = driveStreams();
    const s = parts(createFakeServer({ game: { watchGame: streams.handler } }));
    const game = watchGame(s.api, 7n, s.deps);
    closers.push(() => {
      game.close();
    });
    await s.clock.advance(0);
    streams.fail(serverError(ErrorCode.CLIENT_TOO_OLD));
    await s.letTimePass();
    expect(streams.requests).toHaveLength(1);
    expect(s.onTooOld).toHaveBeenCalled();
  });

  it("goes on for another failure on each stream, so that the cases above are not vacuous", async () => {
    const user: UserStreams = driveStreams();
    const lobby: LobbyStreams = driveStreams();
    const game: GameStreams = driveStreams();
    const s = parts(
      createFakeServer({
        user: { watchUser: user.handler },
        lobby: { watchLobby: lobby.handler },
        game: { watchGame: game.handler },
      }),
    );
    const liveUser = createLiveUser(s.api, s.deps, () => undefined);
    const liveLobby = watchLobby(s.api, s.deps);
    const liveGame = watchGame(s.api, 7n, s.deps);
    closers.push(() => {
      liveUser.close();
      liveLobby.close();
      liveGame.close();
    });
    liveUser.open();
    await s.clock.advance(0);
    for (const streams of [user, lobby, game]) {
      streams.fail(serverError(ErrorCode.INTERNAL));
    }
    await s.letTimePass();
    expect(user.requests.length).toBeGreaterThan(1);
    expect(lobby.requests.length).toBeGreaterThan(1);
    expect(game.requests.length).toBeGreaterThan(1);
  });
});
