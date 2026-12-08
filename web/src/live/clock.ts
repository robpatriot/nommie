/**
 * Time, as the live-state code sees it. The page passes the browser's;
 * tests pass a fake that they advance by hand.
 */
export interface Clock {
  /** Calls `callback` after `ms`, and returns a function that cancels it. */
  readonly setTimeout: (callback: () => void, ms: number) => () => void;
}

export const browserClock: Clock = {
  setTimeout(callback, ms) {
    const id = globalThis.setTimeout(callback, ms);
    return () => {
      globalThis.clearTimeout(id);
    };
  },
};
