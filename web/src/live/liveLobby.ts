import { reportedToApp } from "../api/apiError";
import type { Api } from "../api/client";
import type { LobbyLists } from "../gen/nommie/v1/lobby_pb";
import { startLiveStream, type LiveDeps, type Receipt } from "./liveStream";

/**
 * The lobby's three lists, kept current over `WatchLobby` for as long as it
 * is open. Created outside React; components subscribe to it. `get` is null
 * until the first lists arrive.
 */
export interface LiveLobby {
  readonly get: () => LobbyLists | null;
  readonly subscribe: (listener: () => void) => () => void;
  readonly close: () => void;
}

export function watchLobby(api: Api, deps: LiveDeps): LiveLobby {
  let lists: LobbyLists | null = null;
  const listeners = new Set<() => void>();
  const token = () => lists?.token ?? "";

  const stream = startLiveStream(
    {
      open: (signal) =>
        api.lobby.watchLobby({ lastToken: token() }, { signal }),
      receive(response): Receipt {
        const message = response.message;
        switch (message.case) {
          case "lists":
            lists = message.value;
            for (const listener of listeners) {
              listener();
            }
            return "keep";
          case "heartbeat":
            // A heartbeat names the lists the server holds: another means
            // they were missed, and a new stream sends them.
            return message.value.token === token() ? "keep" : "reopen";
          default:
            return "keep";
        }
      },
      // Signed out: the session reacts, and the page that held the lobby
      // goes with it.
      isFinal: reportedToApp,
    },
    deps,
  );

  return {
    get: () => lists,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    close: stream.close,
  };
}
