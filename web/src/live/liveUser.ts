import { reportedToApp } from "../api/apiError";
import type { Api } from "../api/client";
import type { Account } from "../gen/nommie/v1/user_pb";
import {
  startLiveStream,
  type LiveDeps,
  type LiveStream,
  type Receipt,
} from "./liveStream";

/** The games waiting on the signed-in user, as components read them. */
export interface WaitingGames {
  /** The ids, the one to go to next first. Empty until the first list. */
  readonly get: () => readonly bigint[];
  readonly subscribe: (listener: () => void) => () => void;
}

/**
 * The games waiting on the signed-in user, kept current over `WatchUser`
 * while the stream is open. Created outside React, once, and opened and
 * closed as people sign in and out, so that components keep one object to
 * subscribe to.
 */
export interface LiveUser extends WaitingGames {
  /** Opens the stream, if it is not open. */
  readonly open: () => void;
  /** Closes the stream and forgets the list and its token. */
  readonly close: () => void;
}

const NONE: readonly bigint[] = [];

/**
 * `onAccount` is handed each `account` message: the user and their
 * settings as they now stand.
 */
export function createLiveUser(
  api: Api,
  deps: LiveDeps,
  onAccount: (account: Account) => void,
): LiveUser {
  let gameIds = NONE;
  // Names the list held; sent back when a stream is opened again.
  let token = "";
  let stream: LiveStream | null = null;
  const listeners = new Set<() => void>();

  const set = (next: readonly bigint[]) => {
    gameIds = next;
    for (const listener of listeners) {
      listener();
    }
  };

  return {
    get: () => gameIds,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    open() {
      if (stream) return;
      stream = startLiveStream(
        {
          open: (signal) =>
            api.user.watchUser({ lastToken: token }, { signal }),
          receive(response): Receipt {
            const message = response.message;
            switch (message.case) {
              case "waitingGames":
                token = message.value.token;
                set(message.value.gameIds);
                return "keep";
              case "heartbeat":
                // A heartbeat names the list the server holds: another means
                // the list was missed, and a new stream sends it.
                return message.value.token === token ? "keep" : "reopen";
              case "account":
                onAccount(message.value);
                return "keep";
              default:
                return "keep";
            }
          },
          // Signed out: the session reacts, and closes the stream.
          isFinal: reportedToApp,
        },
        deps,
      );
    },
    close() {
      stream?.close();
      stream = null;
      token = "";
      if (gameIds !== NONE) set(NONE);
    },
  };
}
