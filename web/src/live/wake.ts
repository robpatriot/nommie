/**
 * Moments when a connection is worth trying at once, without waiting out
 * its back-off: the tab becoming visible, or the browser saying it is online.
 * They only speed a retry up; nothing waits for them.
 */
export interface Wake {
  readonly subscribe: (listener: () => void) => () => void;
}

export function browserWake(): Wake {
  return {
    subscribe(listener) {
      const onVisibility = () => {
        if (document.visibilityState === "visible") {
          listener();
        }
      };
      document.addEventListener("visibilitychange", onVisibility);
      window.addEventListener("online", listener);
      return () => {
        document.removeEventListener("visibilitychange", onVisibility);
        window.removeEventListener("online", listener);
      };
    },
  };
}
