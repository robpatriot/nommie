import { reportedToApp, toApiError, type ApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { newTraceId } from "../api/traceId";
import type { LiveGame } from "./liveGame";

/** Where the giving of a locked game's code stands. */
export type EntryState =
  | { readonly status: "idle" }
  | {
      readonly status: "entering";
      readonly code: string;
      /** The code came with the address, and nobody pressed anything. */
      readonly offered: boolean;
    }
  | {
      readonly status: "ended";
      readonly code: string;
      /** Why the code did not open the game, or null when it did. */
      readonly error: ApiError | null;
    };

/**
 * The code of a locked game, given by the viewer or by the address they
 * came to. A plain object outside React, so that strict mode's double mount
 * gives an address's code once.
 */
export interface Entry {
  readonly get: () => EntryState;
  readonly subscribe: (listener: () => void) => () => void;
  /** Gives a code, unless one is being given already. */
  readonly enter: (code: string) => void;
  /**
   * Gives a code by itself if the game is locked, now or once that is
   * known. Offered again while it is being given, as strict mode does, it is
   * given once.
   */
  readonly offer: (code: string) => void;
  readonly close: () => void;
}

const IDLE: EntryState = { status: "idle" };

export function createEntry(api: Api, gameId: bigint, game: LiveGame): Entry {
  let state = IDLE;
  let offered: string | null = null;
  let given = false;
  const listeners = new Set<() => void>();
  const stop = new AbortController();
  // Read through a function: `close` changes it while `give` awaits.
  const stopped = () => stop.signal.aborted;

  const set = (next: EntryState) => {
    state = next;
    for (const listener of listeners) {
      listener();
    }
  };

  const give = async (code: string, byAddress: boolean) => {
    if (state.status === "entering" || stopped()) return;
    set({ status: "entering", code, offered: byAddress });
    let error: ApiError | null = null;
    try {
      await api.game.enterGame({ gameId, code }, { signal: stop.signal });
    } catch (reason) {
      error = toApiError(reason, newTraceId());
    }
    if (stopped()) return;
    if (error?.code === "GAME_NOT_FOUND") {
      // The stream finds the same, and the page says so.
      error = null;
    }
    set({ status: "ended", code, error });
    if (!error) game.reopen();
  };

  const tryOffered = () => {
    if (offered === null || given) return;
    const { status } = game.get();
    if (status === "locked") {
      given = true;
      void give(offered, true);
    } else if (status !== "loading") {
      // Not needed: the viewer may see the game, or there is none.
      given = true;
    }
  };
  const unsubscribe = game.subscribe(tryOffered);

  return {
    get: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    enter(code) {
      void give(code, false);
    },
    offer(code) {
      offered = code;
      given = false;
      tryOffered();
    },
    close() {
      stop.abort();
      unsubscribe();
      state = IDLE;
    },
  };
}

/** The failure to show on the page: none that the session reacts to. */
export function entryFailure(state: EntryState): ApiError | null {
  return state.status === "ended" && state.error && !reportedToApp(state.error)
    ? state.error
    : null;
}
