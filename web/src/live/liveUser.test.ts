import { afterEach, describe, expect, it, vi } from "vitest";
import { createApi } from "../api/client";
import { createFakeClock, createFakeWake } from "../test/fakeClock";
import { driveStreams, type UserStreams } from "../test/drivenStreams";
import { createFakeServer } from "../test/fakeServer";
import { createConnectivity } from "./connectivity";
import { createLiveUser, type LiveUser } from "./liveUser";

let made: LiveUser[] = [];
afterEach(() => {
  for (const user of made) {
    user.close();
  }
  made = [];
});

function setup() {
  const streams: UserStreams = driveStreams();
  const server = createFakeServer({ user: { watchUser: streams.handler } });
  const api = createApi({
    transport: server.transport,
    build: "",
    onSignedOut: vi.fn(),
    onTooOld: vi.fn(),
  });
  const clock = createFakeClock();
  const user = createLiveUser(
    api,
    {
      clock,
      random: () => 0.5,
      wake: createFakeWake(),
      connectivity: createConnectivity(clock),
      reconnected: () => undefined,
    },
    () => undefined,
  );
  made.push(user);
  return {
    user,
    streams,
    clock,
    tokensAsked: () => streams.requests.map((r) => r.lastToken),
    list(ids: bigint[], token: string) {
      streams.send({
        message: { case: "waitingGames", value: { gameIds: ids, token } },
      });
    },
  };
}

describe("the waiting games", () => {
  it("are empty, and no stream is open, until the user object is opened", async () => {
    const s = setup();
    await s.clock.advance(0);
    expect(s.user.get()).toEqual([]);
    expect(s.streams.requests).toHaveLength(0);
  });

  it("are empty until the first list, and the stream asks for everything", async () => {
    const s = setup();
    s.user.open();
    await s.clock.advance(0);
    expect(s.user.get()).toEqual([]);
    expect(s.tokensAsked()).toEqual([""]);
  });

  it("opens one stream however often it is opened", async () => {
    const s = setup();
    s.user.open();
    s.user.open();
    await s.clock.advance(0);
    expect(s.streams.requests).toHaveLength(1);
  });

  it("are the ids of the latest list, the next first, and tell subscribers", async () => {
    const s = setup();
    s.user.open();
    await s.clock.advance(0);
    const listener = vi.fn();
    s.user.subscribe(listener);

    s.list([4n, 2n], "a");
    await s.clock.advance(0);
    expect(s.user.get()).toEqual([4n, 2n]);
    expect(listener).toHaveBeenCalledTimes(1);

    s.list([9n], "b");
    await s.clock.advance(0);
    expect(s.user.get()).toEqual([9n]);
    expect(listener).toHaveBeenCalledTimes(2);
  });

  it("are the same array until the list changes", async () => {
    const s = setup();
    s.user.open();
    await s.clock.advance(0);
    s.list([4n], "a");
    await s.clock.advance(0);
    const held = s.user.get();
    expect(s.user.get()).toBe(held);
    s.streams.send({ message: { case: "heartbeat", value: { token: "a" } } });
    await s.clock.advance(0);
    expect(s.user.get()).toBe(held);
  });

  it("reopen with the token held when a heartbeat names another", async () => {
    const s = setup();
    s.user.open();
    await s.clock.advance(0);
    s.list([4n], "a");
    s.streams.send({ message: { case: "heartbeat", value: { token: "b" } } });
    await s.clock.advance(0);
    expect(s.tokensAsked()).toEqual(["", "a"]);
  });
});

describe("closing", () => {
  it("closes the stream and opens no other", async () => {
    const s = setup();
    s.user.open();
    await s.clock.advance(0);
    s.user.close();
    await s.clock.advance(60_000);
    expect(s.streams.open()).toBe(0);
    expect(s.streams.requests).toHaveLength(1);
  });

  it("forgets the list, and tells subscribers", async () => {
    const s = setup();
    s.user.open();
    await s.clock.advance(0);
    s.list([4n, 2n], "a");
    await s.clock.advance(0);
    const listener = vi.fn();
    s.user.subscribe(listener);

    s.user.close();
    expect(s.user.get()).toEqual([]);
    expect(listener).toHaveBeenCalled();
  });

  it("shows nothing of the first person's list to the next until the next's own arrives", async () => {
    const s = setup();
    s.user.open();
    await s.clock.advance(0);
    s.list([4n, 2n], "first-person");
    await s.clock.advance(0);
    expect(s.user.get()).toEqual([4n, 2n]);

    // The first person signs out; another signs in on the same page.
    s.user.close();
    s.user.open();
    await s.clock.advance(0);
    expect(s.user.get()).toEqual([]);
    expect(s.tokensAsked()).toEqual(["", ""]);

    s.list([7n], "second-person");
    await s.clock.advance(0);
    expect(s.user.get()).toEqual([7n]);
  });
});
