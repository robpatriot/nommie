import { afterEach, describe, expect, it, vi } from "vitest";
import { createApi } from "../api/client";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type {
  BidRequest,
  PlayCardRequest,
} from "../gen/nommie/v1/game_service_pb";
import { Trump } from "../gen/nommie/v1/game_pb";
import { createFakeClock, createFakeWake, settle } from "../test/fakeClock";
import { driveStreams, type GameStreams } from "../test/drivenStreams";
import { createFakeServer, serverError } from "../test/fakeServer";
import { card } from "../test/gameSnapshots";
import { createToasts } from "../toast/toasts";
import { createConnectivity } from "./connectivity";
import { watchGame } from "./liveGame";
import { createMoves, type Move } from "./pendingMove";
import {
  FIRST_RETRY_MS,
  INDICATOR_DELAY_MS,
  SENDING_DELAY_MS,
} from "./timings";

const GAME_ID = 7n;
const BID: Move = { kind: "bid", tricks: 3 };

let closers: (() => void)[] = [];
afterEach(() => {
  for (const close of closers) {
    close();
  }
  closers = [];
});

type Answer = () => { version: bigint };

/**
 * A game held at version 1, and its moves, over the fake server. Each call
 * of an action is answered by the next of `answers`, and by success once
 * they run out.
 */
async function setup(...answers: Answer[]) {
  const streams: GameStreams = driveStreams();
  const answer = () => (answers.shift() ?? (() => ({ version: 2n })))();
  const server = createFakeServer({
    game: {
      watchGame: streams.handler,
      bid: answer,
      chooseTrump: answer,
      playCard: answer,
    },
  });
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
  const deps = {
    clock,
    random: () => 0.5,
    wake,
    connectivity,
    reconnected: () => undefined,
  };
  const toasts = createToasts(clock);
  const game = watchGame(api, GAME_ID, deps);
  const moves = createMoves(api, GAME_ID, game, toasts, deps);
  closers.push(moves.close, game.close);

  const snapshot = async (version: bigint) => {
    streams.send({
      message: { case: "snapshot", value: { gameId: GAME_ID, version } },
    });
    await settle();
  };
  await vi.waitFor(() => {
    expect(streams.open()).toBe(1);
  });
  await snapshot(1n);

  return {
    streams,
    server,
    clock,
    wake,
    connectivity,
    toasts,
    moves,
    onSignedOut,
    snapshot,
    /** The action calls the server received, oldest first. */
    sent: () =>
      server.received.filter((call) => !call.procedure.endsWith("WatchGame")),
  };
}

const refuse = (code: ErrorCode, params?: Record<string, string>) => () => {
  throw serverError(code, params);
};

describe("a pending move", () => {
  it("is held from the moment it is made, with the version of the game it was made on", async () => {
    const { moves, sent } = await setup();
    moves.send(BID);
    expect(moves.get()).toEqual({ move: BID, basedOn: 1n, sending: false });

    await settle();
    expect(sent()).toHaveLength(1);
    expect(sent()[0]?.procedure).toBe("nommie.v1.GameService/Bid");
    expect(sent()[0]?.message).toMatchObject({
      gameId: GAME_ID,
      version: 1n,
      tricks: 3,
    });
  });

  it("sends each kind of move by its own call", async () => {
    const { moves, sent, snapshot } = await setup();
    moves.send({ kind: "trump", trump: Trump.HEARTS });
    await settle();
    await snapshot(2n);
    moves.send({ kind: "card", card: card("QH") });
    await settle();

    expect(sent().map((call) => call.procedure)).toEqual([
      "nommie.v1.GameService/ChooseTrump",
      "nommie.v1.GameService/PlayCard",
    ]);
    expect(sent()[0]?.message).toMatchObject({ trump: Trump.HEARTS });
    expect((sent()[1]?.message as PlayCardRequest).card).toMatchObject(
      card("QH"),
    );
    expect((sent()[1]?.message as PlayCardRequest).version).toBe(2n);
  });

  it("stays pending after the server accepts it, until the game moves on", async () => {
    const { moves, snapshot, toasts } = await setup();
    moves.send(BID);
    await settle();
    expect(moves.get()?.move).toBe(BID);

    await snapshot(2n);
    expect(moves.get()).toBeNull();
    expect(toasts.list()).toEqual([]);
  });

  it("tells its subscribers when it is made and when it is dropped", async () => {
    const { moves, snapshot } = await setup();
    const listener = vi.fn();
    moves.subscribe(listener);

    moves.send(BID);
    expect(listener).toHaveBeenCalledTimes(1);
    await settle();
    await snapshot(2n);
    expect(listener).toHaveBeenCalledTimes(2);
  });

  it("ignores a second move while one is pending", async () => {
    const { moves, sent } = await setup();
    moves.send(BID);
    moves.send({ kind: "bid", tricks: 5 });
    await settle();

    expect(moves.get()?.move).toBe(BID);
    expect(sent()).toHaveLength(1);
  });

  it("is dropped with a toast when the server refuses it", async () => {
    const { moves, toasts, sent } = await setup(
      refuse(ErrorCode.BID_NOT_ALLOWED, { reason: "BID_REASON_DEALER_SUM" }),
    );
    moves.send(BID);
    await settle();

    expect(moves.get()).toBeNull();
    expect(
      toasts.list().map((toast) => toast.kind === "error" && toast.error.code),
    ).toEqual(["BID_NOT_ALLOWED"]);
    expect(sent()).toHaveLength(1);
  });

  it("says the game changed when the first attempt meets a version conflict", async () => {
    const { moves, toasts } = await setup(refuse(ErrorCode.VERSION_CONFLICT));
    moves.send(BID);
    await settle();

    expect(moves.get()).toBeNull();
    expect(
      toasts.list().map((toast) => toast.kind === "error" && toast.error.code),
    ).toEqual(["VERSION_CONFLICT"]);
  });

  it("is marked as sending once it has gone unanswered for SENDING_DELAY_MS", async () => {
    const { moves, clock, server } = await setup();
    server.offline = true;
    moves.send(BID);
    await clock.advance(SENDING_DELAY_MS - 1);
    expect(moves.get()?.sending).toBe(false);

    await clock.advance(1);
    expect(moves.get()).toEqual({ move: BID, basedOn: 1n, sending: true });
  });

  it("is never marked as sending when the server answers in time", async () => {
    const { moves, clock } = await setup();
    moves.send(BID);
    await clock.advance(10 * SENDING_DELAY_MS);
    expect(moves.get()).toEqual({ move: BID, basedOn: 1n, sending: false });
  });

  it("is sent again exactly as first sent after a failure waiting may cure", async () => {
    const { moves, clock, sent, toasts } = await setup(
      refuse(ErrorCode.SERVICE_UNAVAILABLE),
      refuse(ErrorCode.TIMEOUT),
    );
    moves.send(BID);
    await settle();
    expect(sent()).toHaveLength(1);
    expect(moves.get()?.move).toBe(BID);

    await clock.advance(FIRST_RETRY_MS);
    expect(sent()).toHaveLength(2);
    await clock.advance(2 * FIRST_RETRY_MS);
    expect(sent()).toHaveLength(3);

    const requests = sent().map((call) => call.message as BidRequest);
    expect(requests.map((request) => request.version)).toEqual([1n, 1n, 1n]);
    expect(requests.map((request) => request.tricks)).toEqual([3, 3, 3]);
    expect(moves.get()?.move).toBe(BID);
    expect(toasts.list()).toEqual([]);
  });

  it("is kept and sent again when the network is down, and at once when the browser comes back", async () => {
    const { moves, server, clock, wake, sent } = await setup();
    server.offline = true;
    moves.send(BID);
    await clock.advance(FIRST_RETRY_MS);
    await clock.advance(2 * FIRST_RETRY_MS);
    expect(sent()).toHaveLength(0);
    expect(moves.get()?.move).toBe(BID);

    server.offline = false;
    wake.fire();
    await settle();
    expect(sent()).toHaveLength(1);
    expect((sent()[0]?.message as BidRequest).version).toBe(1n);
  });

  it("says nothing when a repeated attempt meets a version conflict: the first attempt landed", async () => {
    const { moves, clock, toasts, snapshot } = await setup(
      refuse(ErrorCode.TIMEOUT),
      refuse(ErrorCode.VERSION_CONFLICT),
    );
    moves.send(BID);
    await clock.advance(FIRST_RETRY_MS);

    expect(moves.get()).toBeNull();
    expect(toasts.list()).toEqual([]);
    await snapshot(2n);
    expect(moves.get()).toBeNull();
  });

  it("is not sent again once the game has moved on", async () => {
    const { moves, clock, sent, snapshot, toasts } = await setup(
      refuse(ErrorCode.SERVICE_UNAVAILABLE),
    );
    moves.send(BID);
    await settle();
    await snapshot(2n);
    expect(moves.get()).toBeNull();

    await clock.advance(60_000);
    expect(sent()).toHaveLength(1);
    expect(toasts.list()).toEqual([]);
  });

  it("waits out a rate limit before it is sent again", async () => {
    const { moves, clock, wake, sent } = await setup(
      refuse(ErrorCode.RATE_LIMITED, { retry_after: "3" }),
    );
    moves.send(BID);
    await settle();
    wake.fire();
    await clock.advance(2_999);
    expect(sent()).toHaveLength(1);

    await clock.advance(1);
    expect(sent()).toHaveLength(2);
  });

  it("raises the reconnecting indicator while it cannot be sent, and clears it when it lands", async () => {
    const { moves, clock, connectivity, snapshot } = await setup(
      refuse(ErrorCode.SERVICE_UNAVAILABLE),
      refuse(ErrorCode.SERVICE_UNAVAILABLE),
      refuse(ErrorCode.SERVICE_UNAVAILABLE),
    );
    moves.send(BID);
    await clock.advance(INDICATOR_DELAY_MS);
    expect(connectivity.get().reconnecting).toBe(true);
    expect(connectivity.get().failure?.code).toBe("SERVICE_UNAVAILABLE");

    await clock.advance(10_000);
    await snapshot(2n);
    expect(moves.get()).toBeNull();
    expect(connectivity.get().reconnecting).toBe(false);
  });

  it("leaves being signed out to the session, with no toast", async () => {
    const { moves, toasts, onSignedOut } = await setup(
      refuse(ErrorCode.UNAUTHENTICATED),
    );
    moves.send(BID);
    await settle();

    expect(moves.get()).toBeNull();
    expect(onSignedOut).toHaveBeenCalled();
    expect(toasts.list()).toEqual([]);
  });

  it("is dropped when the game is deleted", async () => {
    const { moves, streams, clock, sent } = await setup(
      refuse(ErrorCode.SERVICE_UNAVAILABLE),
    );
    moves.send(BID);
    await settle();
    expect(moves.get()?.move).toBe(BID);

    streams.send({ message: { case: "deleted", value: {} } });
    await settle();
    expect(moves.get()).toBeNull();
    await clock.advance(60_000);
    expect(sent()).toHaveLength(1);
  });

  it("is no longer marked as sending once the server has answered", async () => {
    const { moves, clock, server, wake } = await setup();
    server.offline = true;
    moves.send(BID);
    await clock.advance(SENDING_DELAY_MS);
    expect(moves.get()?.sending).toBe(true);

    server.offline = false;
    wake.fire();
    await settle();
    expect(moves.get()).toEqual({ move: BID, basedOn: 1n, sending: false });
  });

  it("keeps a newer move when a move the game left behind is refused late", async () => {
    let refuseFirst: () => void = () => undefined;
    const late = () =>
      new Promise<{ version: bigint }>((_, reject) => {
        refuseFirst = () => {
          reject(serverError(ErrorCode.VERSION_CONFLICT));
        };
      });
    const { moves, snapshot, sent, toasts } = await setup(
      late as unknown as Answer,
    );
    moves.send(BID);
    await settle();
    await snapshot(2n);
    expect(moves.get()).toBeNull();

    const next: Move = { kind: "bid", tricks: 1 };
    moves.send(next);
    await settle();
    refuseFirst();
    await settle();

    expect(moves.get()?.move).toBe(next);
    expect(moves.get()?.basedOn).toBe(2n);
    expect(sent()).toHaveLength(2);
    expect(
      toasts.list().map((toast) => toast.kind === "error" && toast.error.code),
    ).toEqual(["VERSION_CONFLICT"]);
  });

  it("makes no further call when it is closed while waiting to send again", async () => {
    const { moves, clock, sent } = await setup(
      refuse(ErrorCode.SERVICE_UNAVAILABLE),
    );
    moves.send(BID);
    await settle();
    moves.close();
    await clock.advance(60_000);
    expect(sent()).toHaveLength(1);
  });

  it("makes no move once it is closed", async () => {
    const { moves, sent } = await setup();
    moves.close();
    moves.send(BID);
    await settle();
    expect(moves.get()).toBeNull();
    expect(sent()).toHaveLength(0);
  });
});
