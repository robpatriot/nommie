import { describe, expect, it } from "vitest";
import { ApiError } from "../api/apiError";
import { createFakeClock } from "../test/fakeClock";
import { createConnectivity } from "./connectivity";
import { INDICATOR_DELAY_MS } from "./timings";

const failure = (code: "TIMEOUT" | "NETWORK_ERROR", traceId: string) =>
  new ApiError(code, {}, traceId);

describe("connectivity", () => {
  it("shows while any connection has been down for the delay", async () => {
    const clock = createFakeClock();
    const connectivity = createConnectivity(clock);
    const a = connectivity.source();
    const b = connectivity.source();
    a.up();
    b.down();
    await clock.advance(INDICATOR_DELAY_MS);
    expect(connectivity.get().reconnecting).toBe(true);
    b.up();
    expect(connectivity.get().reconnecting).toBe(false);
  });

  it("does not restart the delay when a down connection fails again", async () => {
    const clock = createFakeClock();
    const connectivity = createConnectivity(clock);
    const source = connectivity.source();
    source.down(failure("TIMEOUT", "a"));
    await clock.advance(INDICATOR_DELAY_MS - 1);
    source.down(failure("TIMEOUT", "b"));
    await clock.advance(1);
    expect(connectivity.get().reconnecting).toBe(true);
  });

  it("carries the latest failure of the connections that are down", async () => {
    const clock = createFakeClock();
    const connectivity = createConnectivity(clock);
    const a = connectivity.source();
    const b = connectivity.source();
    a.down(failure("TIMEOUT", "first"));
    b.down(failure("NETWORK_ERROR", "second"));
    await clock.advance(INDICATOR_DELAY_MS);
    expect(connectivity.get().failure?.traceId).toBe("second");
    b.up();
    expect(connectivity.get().failure?.traceId).toBe("first");
  });

  it("forgets a closed connection, and its pending delay", async () => {
    const clock = createFakeClock();
    const connectivity = createConnectivity(clock);
    const source = connectivity.source();
    source.down();
    source.close();
    await clock.advance(INDICATOR_DELAY_MS);
    expect(connectivity.get()).toEqual({ reconnecting: false, failure: null });
  });
});
