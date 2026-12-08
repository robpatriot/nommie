import type { Clock } from "../live/clock";
import type { Wake } from "../live/wake";

/** A clock that moves only when a test moves it. */
export interface FakeClock extends Clock {
  /** Milliseconds since the clock was made. */
  readonly now: () => number;
  /**
   * Moves time on by `ms`, firing each timer that falls due, in order, and
   * letting the work each one starts run before the next.
   */
  readonly advance: (ms: number) => Promise<void>;
}

interface Timer {
  readonly due: number;
  readonly order: number;
  readonly callback: () => void;
}

export function createFakeClock(): FakeClock {
  let now = 0;
  let order = 0;
  const timers = new Set<Timer>();

  return {
    now: () => now,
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

/**
 * Lets the work already started run to where it waits on something the
 * test controls: a timer, a message or an answer. It yields to the event
 * loop a few times, which is what Connect's in-memory transport needs to
 * pass a message along; it waits on no time.
 */
export async function settle(): Promise<void> {
  for (let i = 0; i < 5; i++) {
    await new Promise<void>((resolve) => {
      setTimeout(resolve, 0);
    });
  }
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
