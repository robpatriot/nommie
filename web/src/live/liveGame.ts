import { reportedToApp } from "../api/apiError";
import type { Api } from "../api/client";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { WatchGameResponse } from "../gen/nommie/v1/game_service_pb";
import {
  startLiveStream,
  type LiveDeps,
  type LiveStreamOptions,
  type Receipt,
} from "./liveStream";

export type LiveGameState =
  /** No snapshot has arrived yet. */
  | { readonly status: "loading" }
  /** The latest snapshot the server sent. It replaces every earlier one. */
  | { readonly status: "ready"; readonly game: GameSnapshot }
  /** The game was deleted while it was watched. */
  | { readonly status: "deleted" }
  /** There is no such game. */
  | { readonly status: "notFound" }
  /**
   * The game is locked, and the viewer has neither a seat in it nor given
   * its code. The stream is closed until `reopen`.
   */
  | { readonly status: "locked" };

/**
 * One game, as the server last sent it, kept current over `WatchGame` for as
 * long as it is open. Created outside React; components subscribe to it.
 * Only the server writes this state: a pending move is held elsewhere and
 * laid over it when drawn.
 */
export interface LiveGame {
  readonly get: () => LiveGameState;
  readonly subscribe: (listener: () => void) => () => void;
  /** Opens the stream again for a locked game whose code has been given. */
  readonly reopen: () => void;
  readonly close: () => void;
}

export function watchGame(api: Api, gameId: bigint, deps: LiveDeps): LiveGame {
  let state: LiveGameState = { status: "loading" };
  const listeners = new Set<() => void>();

  const set = (next: LiveGameState) => {
    state = next;
    for (const listener of listeners) {
      listener();
    }
  };
  const version = () => (state.status === "ready" ? state.game.version : 0n);

  const options: LiveStreamOptions<WatchGameResponse> = {
    open: (signal) =>
      api.game.watchGame({ gameId, lastVersion: version() }, { signal }),
    receive(response): Receipt {
      const message = response.message;
      switch (message.case) {
        case "snapshot":
          // The server never sends an older version; the page checks too.
          if (message.value.version > version()) {
            set({ status: "ready", game: message.value });
          }
          return "keep";
        case "heartbeat":
          // A heartbeat ahead of what is held means a snapshot was missed:
          // a new stream sends it.
          return message.value.version > version() ? "reopen" : "keep";
        case "deleted":
          set({ status: "deleted" });
          return "finish";
        default:
          return "keep";
      }
    },
    isFinal(error) {
      if (error.code === "GAME_NOT_FOUND") {
        set({ status: "notFound" });
        return true;
      }
      if (error.code === "GAME_LOCKED") {
        set({ status: "locked" });
        return true;
      }
      // Signed out or too old: the session reacts, and closes what the
      // page holds.
      return reportedToApp(error);
    },
  };
  let closed = false;
  let stream = startLiveStream(options, deps);

  return {
    get: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    reopen() {
      if (closed || state.status !== "locked") return;
      set({ status: "loading" });
      stream = startLiveStream(options, deps);
    },
    close() {
      closed = true;
      stream.close();
    },
  };
}
