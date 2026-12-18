import { describe, expect, it, vi } from "vitest";
import { createApi } from "../api/client";
import { driveStreams, type GameStreams } from "../test/drivenStreams";
import { createFakeClock, createFakeWake } from "../test/fakeClock";
import { createFakeServer } from "../test/fakeServer";
import { createToasts } from "../toast/toasts";
import { createConnectivity } from "./connectivity";
import { DEFAULT_PAUSES } from "./display";
import { createGames } from "./games";

/** A game held open, its calls answered as the test chooses. */
async function setup(leaveDeleted = false) {
  const streams: GameStreams = driveStreams();
  const server = createFakeServer({
    game: {
      watchGame: streams.handler,
      deleteGame: () => ({}),
      leaveGame: () => ({
        version: leaveDeleted ? 0n : 5n,
        deleted: leaveDeleted,
      }),
    },
  });
  const api = createApi({
    transport: server.transport,
    build: "",
    onSignedOut: vi.fn(),
    onTooOld: vi.fn(),
  });
  const clock = createFakeClock();
  const toasts = createToasts(clock);
  const games = createGames(
    api,
    toasts,
    {
      clock,
      random: () => 0.5,
      wake: createFakeWake(),
      connectivity: createConnectivity(clock),
      reconnected: () => undefined,
    },
    () => DEFAULT_PAUSES,
  );
  games.take(7n);
  await vi.waitFor(() => {
    expect(streams.open()).toBe(1);
  });
  streams.send({
    message: {
      case: "snapshot",
      value: { gameId: 7n, version: 1n, name: "Sam’s game" },
    },
  });
  await vi.waitFor(() => {
    expect(games.get(7n).status).toBe("ready");
  });
  return {
    games,
    toasts,
    /** Says on the stream that the game is deleted, and waits for it to show. */
    async streamDeleted() {
      streams.send({ message: { case: "deleted", value: {} } });
      await vi.waitFor(() => {
        expect(games.get(7n).status).toBe("deleted");
      });
    },
  };
}

const deletedNotices = (toasts: { list: () => readonly unknown[] }) =>
  toasts
    .list()
    .filter(
      (toast) =>
        (toast as { notice?: { key: string } }).notice?.key === "gameDeleted",
    );

describe("the notice that a game was deleted", () => {
  it("is not raised when the viewer's own delete was answered before the stream said deleted", async () => {
    const room = await setup();
    expect(await room.games.run(7n, { kind: "delete" })).toBe(true);
    await room.streamDeleted();
    expect(deletedNotices(room.toasts)).toHaveLength(0);
  });

  it("is not raised when the viewer's own leave, answered as deleted, came before the stream", async () => {
    const room = await setup(true);
    expect(await room.games.run(7n, { kind: "leave" })).toBe(true);
    await room.streamDeleted();
    expect(deletedNotices(room.toasts)).toHaveLength(0);
  });

  it("is raised when the viewer's leave left the game standing and it was deleted afterwards", async () => {
    const room = await setup(false);
    expect(await room.games.run(7n, { kind: "leave" })).toBe(true);
    await room.streamDeleted();
    expect(deletedNotices(room.toasts)).toHaveLength(1);
  });

  it("is raised, naming the game, when no action of the viewer's is in hand", async () => {
    const room = await setup();
    await room.streamDeleted();
    expect(room.toasts.list()).toMatchObject([
      { kind: "notice", notice: { key: "gameDeleted", name: "Sam’s game" } },
    ]);
  });
});
