import type { SystemScheme } from "../settings/systemScheme";

/** The device's colour scheme, which a test changes with `set`. */
export interface FakeScheme extends SystemScheme {
  readonly set: (scheme: "light" | "dark") => void;
}

export function createFakeScheme(
  initial: "light" | "dark" = "light",
): FakeScheme {
  let scheme = initial;
  const listeners = new Set<() => void>();
  return {
    get: () => scheme,
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    set(next) {
      scheme = next;
      for (const listener of [...listeners]) {
        listener();
      }
    },
  };
}
