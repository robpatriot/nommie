import type { Api } from "../api/client";
import type { LobbyLists } from "../gen/nommie/v1/lobby_pb";
import { watchLobby, type LiveLobby } from "./liveLobby";
import type { LiveDeps } from "./liveStream";

/**
 * The lobby's lists while a page uses them. The stream is opened by the
 * first `take` and closed once nothing holds it, after the task in hand,
 * so React's development double mount, which releases and takes again at
 * once, keeps one stream. The lists are not kept when it closes: a page
 * that returns shows nothing until the new stream's first lists.
 */
export interface Lobby {
  /** Starts using the lobby, opening its stream if it is not open. */
  readonly take: () => void;
  /** Stops one use of the lobby, taken earlier. */
  readonly release: () => void;
  /** The lists, or null until they arrive or while nothing holds the lobby. */
  readonly get: () => LobbyLists | null;
  readonly subscribe: (listener: () => void) => () => void;
}

export function createLobby(api: Api, deps: LiveDeps): Lobby {
  let live: (LiveLobby & { stopListening: () => void }) | null = null;
  let users = 0;
  const listeners = new Set<() => void>();
  const changed = () => {
    for (const listener of listeners) {
      listener();
    }
  };

  return {
    take() {
      users++;
      if (!live) {
        const opened = watchLobby(api, deps);
        live = { ...opened, stopListening: opened.subscribe(changed) };
      }
    },
    release() {
      users--;
      queueMicrotask(() => {
        if (users === 0 && live) {
          live.stopListening();
          live.close();
          live = null;
          changed();
        }
      });
    },
    get: () => live?.get() ?? null,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}
