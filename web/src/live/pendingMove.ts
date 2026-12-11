import type { Api } from "../api/client";
import { toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import type { Card, Trump } from "../gen/nommie/v1/game_pb";
import type { Toasts } from "../toast/toasts";
import { Backoff, isTransient } from "./backoff";
import type { ConnectivitySource } from "./connectivity";
import type { LiveGame } from "./liveGame";
import type { LiveDeps } from "./liveStream";
import { pause } from "./pause";
import { SENDING_DELAY_MS } from "./timings";

/** A player's own action in a round. */
export type Move =
  | { readonly kind: "bid"; readonly tricks: number }
  | { readonly kind: "trump"; readonly trump: Trump }
  | { readonly kind: "card"; readonly card: Card };

/** A move the player has made and the server has not yet shown. */
export interface PendingMove {
  readonly move: Move;
  /** The version of the game the move was made on, and is sent with. */
  readonly basedOn: bigint;
  /** The server has not answered it for SENDING_DELAY_MS. */
  readonly sending: boolean;
}

/**
 * The one move a player may have in hand for a game, held beside the game
 * and never written into it: what is drawn is the server's state with this
 * laid on top, so there is nothing to roll back.
 *
 * - It is dropped as soon as the game moves past the version it was made
 *   on. The version rises by one with each change, so the game then either
 *   holds the move or has refused it.
 * - A refusal drops it and raises a toast. A version conflict on a repeated
 *   attempt raises none: the first attempt usually landed, and the game
 *   shows what is true.
 * - A failure that waiting may cure keeps it, and it is sent again exactly
 *   as first sent, by the streams' back-off, until it is answered or the
 *   game moves on.
 */
export interface Moves {
  readonly get: () => PendingMove | null;
  readonly subscribe: (listener: () => void) => () => void;
  /** Makes a move. Ignored while another is pending or no game is held. */
  readonly send: (move: Move) => void;
  /** Drops any move and stops every retry. */
  readonly close: () => void;
}

export function createMoves(
  api: Api,
  gameId: bigint,
  game: LiveGame,
  toasts: Toasts,
  deps: LiveDeps,
): Moves {
  let pending: PendingMove | null = null;
  const listeners = new Set<() => void>();
  const stop = new AbortController();
  // Read through a function: `close` changes it while `run` awaits.
  const stopped = () => stop.signal.aborted;

  // Ends the wait before a repeat when the move is dropped. The call
  // itself is left to finish: its answer may be a refusal to report.
  let wait = new AbortController();

  const set = (next: PendingMove | null) => {
    pending = next;
    if (!next) {
      wait.abort();
    }
    for (const listener of listeners) {
      listener();
    }
  };

  /** Whether `move` is the one still pending. */
  const current = (move: Move) => pending?.move === move;

  const unsubscribe = game.subscribe(() => {
    const state = game.get();
    if (
      pending &&
      (state.status !== "ready" || state.game.version > pending.basedOn)
    ) {
      set(null);
    }
  });

  const call = (move: Move, version: bigint) => {
    const options = { signal: stop.signal };
    switch (move.kind) {
      case "bid":
        return api.game.bid({ gameId, version, tricks: move.tricks }, options);
      case "trump":
        return api.game.chooseTrump(
          { gameId, version, trump: move.trump },
          options,
        );
      case "card":
        return api.game.playCard({ gameId, version, card: move.card }, options);
    }
  };

  const run = async (move: Move, basedOn: bigint) => {
    const backoff = new Backoff(deps.random);
    let source: ConnectivitySource | null = null;
    const cancelMark = deps.clock.setTimeout(() => {
      if (current(move)) {
        set({ move, basedOn, sending: true });
      }
    }, SENDING_DELAY_MS);

    try {
      for (let attempt = 1; !stopped(); attempt++) {
        try {
          await call(move, basedOn);
          // It landed. It stays pending until the stream shows it, and is
          // no longer being sent.
          if (pending?.move === move && pending.sending) {
            set({ move, basedOn, sending: false });
          }
          return;
        } catch (reason) {
          if (stopped()) {
            return;
          }
          const error = toApiError(reason, newTraceId());
          if (!isTransient(error)) {
            if (current(move)) {
              set(null);
            }
            const repeated = error.code === "VERSION_CONFLICT" && attempt > 1;
            // Signed out: the session reacts, and says so itself.
            if (!repeated && error.code !== "UNAUTHENTICATED") {
              toasts.showError(error);
            }
            return;
          }
          // The game moved on while this attempt was out: it holds the move
          // or has refused it, and a repeat could only be refused.
          if (!current(move)) {
            return;
          }
          source ??= deps.connectivity.source();
          source.down(error);
          const { ms, floor } = backoff.after(error);
          await pause(deps.clock, deps.wake, ms, wait.signal, floor);
          if (!current(move)) {
            return;
          }
        }
      }
    } finally {
      cancelMark();
      source?.close();
    }
  };

  return {
    get: () => pending,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    send(move) {
      const state = game.get();
      if (pending || stopped() || state.status !== "ready") {
        return;
      }
      const basedOn = state.game.version;
      wait = new AbortController();
      set({ move, basedOn, sending: false });
      void run(move, basedOn);
    },
    close() {
      stop.abort();
      wait.abort();
      unsubscribe();
      pending = null;
    },
  };
}
