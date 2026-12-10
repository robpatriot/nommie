import { describe, expect, it, vi } from "vitest";
import { createApi } from "../api/client";
import { createFakeClock, createFakeWake } from "../test/fakeClock";
import { driveStreams, type GameStreams } from "../test/drivenStreams";
import { createFakeServer } from "../test/fakeServer";
import { createConnectivity } from "./connectivity";
import { createGames } from "./games";

// Only these tests can tell a doubled stream: in strict mode React takes and
// releases a game within one task, and a game closed at once never reaches
// the fake server, so a page's test sees nothing amiss.

function setup() {
  const streams: GameStreams = driveStreams();
  const server = createFakeServer({ game: { watchGame: streams.handler } });
  const api = createApi({ transport: server.transport, onSignedOut: vi.fn() });
  const clock = createFakeClock();
  const games = createGames(api, {
    clock,
    random: () => 0.5,
    wake: createFakeWake(),
    connectivity: createConnectivity(clock),
  });
  return { games, streams };
}

describe("createGames", () => {
  it("shares one game between every use of it", () => {
    const { games } = setup();
    expect(games.take(7n)).toBe(games.take(7n));
  });

  it("keeps a game released and taken again at once, as React's remount does", async () => {
    const { games, streams } = setup();
    const first = games.take(7n);
    games.release(7n);
    expect(games.take(7n)).toBe(first);

    await vi.waitFor(() => {
      expect(streams.open()).toBe(1);
    });
    expect(streams.requests).toHaveLength(1);
  });

  it("closes a game once nothing uses it", async () => {
    const { games, streams } = setup();
    games.take(7n);
    games.take(7n);
    await vi.waitFor(() => {
      expect(streams.open()).toBe(1);
    });

    games.release(7n);
    await Promise.resolve();
    expect(streams.open()).toBe(1);

    games.release(7n);
    await vi.waitFor(() => {
      expect(streams.open()).toBe(0);
    });
    expect(games.get(7n)).toEqual({ status: "loading" });
  });
});
