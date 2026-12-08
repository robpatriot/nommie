import type { Api } from "../api/client";
import { startLiveStream, type LiveDeps, type Receipt } from "./liveStream";

/** The games waiting on the signed-in user, the one to go to next first. */
export interface WaitingGames {
  readonly gameIds: readonly bigint[];
  /** Names the list; sent back when a stream is opened again. */
  readonly token: string;
}

/**
 * The games waiting on the signed-in user, kept current over `WatchUser`
 * while they are signed in. Created outside React; components subscribe
 * to it. `get` is null until the first list arrives.
 */
export interface LiveUser {
  readonly get: () => WaitingGames | null;
  readonly subscribe: (listener: () => void) => () => void;
  readonly close: () => void;
}

export function watchUser(api: Api, deps: LiveDeps): LiveUser {
  let waiting: WaitingGames | null = null;
  const listeners = new Set<() => void>();
  const token = () => waiting?.token ?? "";

  const stream = startLiveStream(
    {
      open: (signal) => api.user.watchUser({ lastToken: token() }, { signal }),
      receive(response): Receipt {
        const message = response.message;
        switch (message.case) {
          case "waitingGames":
            waiting = {
              gameIds: message.value.gameIds,
              token: message.value.token,
            };
            for (const listener of listeners) {
              listener();
            }
            return "keep";
          case "heartbeat":
            // A heartbeat names the list the server holds: another means
            // the list was missed, and a new stream sends it.
            return message.value.token === token() ? "keep" : "reopen";
          default:
            return "keep";
        }
      },
      // Signed out: the session reacts, and closes the stream.
      isFinal: (error) => error.code === "UNAUTHENTICATED",
    },
    deps,
  );

  return {
    get: () => waiting,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    close: stream.close,
  };
}
