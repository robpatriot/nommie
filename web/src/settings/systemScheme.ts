/** The colour scheme the device gives, and its changes. */
export interface SystemScheme {
  readonly get: () => "light" | "dark";
  readonly subscribe: (listener: () => void) => () => void;
}

/** The browser's, from its `prefers-color-scheme`. */
export function browserSystemScheme(): SystemScheme {
  const query = matchMedia("(prefers-color-scheme: dark)");
  return {
    get: () => (query.matches ? "dark" : "light"),
    subscribe(listener) {
      query.addEventListener("change", listener);
      return () => {
        query.removeEventListener("change", listener);
      };
    },
  };
}
