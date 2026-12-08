import type { Clock } from "./clock";
import type { Wake } from "./wake";

/**
 * Waits `ms` on `clock`, and ends at once when `stop` is aborted. A wake-up
 * ends it early, so that a page coming back retries at once, but never
 * before `floor`: a wait the server set is kept. A wake-up during the floor
 * ends the wait as the floor ends.
 */
export function pause(
  clock: Clock,
  wake: Wake,
  ms: number,
  stop: AbortSignal,
  floor = 0,
): Promise<void> {
  return new Promise((resolve) => {
    if (stop.aborted) {
      resolve();
      return;
    }
    let woken = false;
    let floorPassed = floor <= 0;
    const cancels: (() => void)[] = [];
    const done = () => {
      for (const cancel of cancels) {
        cancel();
      }
      stop.removeEventListener("abort", done);
      resolve();
    };
    cancels.push(clock.setTimeout(done, ms));
    if (!floorPassed) {
      cancels.push(
        clock.setTimeout(() => {
          floorPassed = true;
          if (woken) {
            done();
          }
        }, floor),
      );
    }
    cancels.push(
      wake.subscribe(() => {
        woken = true;
        if (floorPassed) {
          done();
        }
      }),
    );
    stop.addEventListener("abort", done);
  });
}
