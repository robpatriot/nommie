import type { Clock } from "../live/clock";
import type { Wake } from "../live/wake";

/** The instant a fake clock starts at: noon UTC on 1 June 2026. */
export const FAKE_CLOCK_START_MS = Date.UTC(2026, 5, 1, 12);

/**
 * A clock that moves only when a test moves it. Its time starts at
 * `FAKE_CLOCK_START_MS`.
 */
export interface FakeClock extends Clock {
  /**
   * Moves time on by `ms`, firing each timer that falls due, in order, and
   * letting the work each one starts run before the next.
   */
  readonly advance: (ms: number) => Promise<void>;
  /**
   * The device sleeps for `ms`: the time of day moves on, and no timer does.
   * Each fires as long after the sleep as it had left before it.
   */
  readonly sleep: (ms: number) => void;
}

interface Timer {
  readonly due: number;
  readonly order: number;
  readonly callback: () => void;
}

export function createFakeClock(): FakeClock {
  // Timers run on time awake; the time of day adds the time asleep to it.
  let now = FAKE_CLOCK_START_MS;
  let slept = 0;
  let order = 0;
  const timers = new Set<Timer>();

  return {
    now: () => now + slept,
    sleep(ms) {
      slept += ms;
    },
    setTimeout(callback, ms) {
      const timer = { due: now + ms, order: order++, callback };
      timers.add(timer);
      return () => {
        timers.delete(timer);
      };
    },
    async advance(ms) {
      const target = now + ms;
      for (;;) {
        await settle();
        let next: Timer | null = null;
        for (const timer of timers) {
          if (
            timer.due <= target &&
            (!next ||
              timer.due < next.due ||
              (timer.due === next.due && timer.order < next.order))
          ) {
            next = timer;
          }
        }
        if (!next) {
          break;
        }
        timers.delete(next);
        now = next.due;
        next.callback();
      }
      now = target;
      await settle();
    },
  };
}

// Node's, which the app's types leave out. Tests run only on Node.
declare function setImmediate(callback: () => void): unknown;

/**
 * Lets the work already started run to where it waits on something the
 * test controls: a timer, a message or an answer. It yields to the event
 * loop once: every promise chain already started, Connect's in-memory
 * transport included, finishes before the turn ends; it waits on no time.
 * It yields with setImmediate, not a zero timer: Node holds a timer for at
 * least a millisecond, and tests that advance the clock in many steps then
 * take seconds.
 */
export async function settle(): Promise<void> {
  await new Promise<void>((resolve) => {
    setImmediate(resolve);
  });
}

/** The tab becoming visible or the browser coming online, when a test says. */
export interface FakeWake extends Wake {
  readonly fire: () => void;
}

export function createFakeWake(): FakeWake {
  const listeners = new Set<() => void>();
  return {
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    fire() {
      for (const listener of [...listeners]) {
        listener();
      }
    },
  };
}
