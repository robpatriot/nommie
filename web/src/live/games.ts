import type { Api } from "../api/client";
import { watchGame, type LiveGame, type LiveGameState } from "./liveGame";
import type { LiveDeps } from "./liveStream";
import {
  createMoves,
  type Move,
  type Moves,
  type PendingMove,
} from "./pendingMove";
import type { Toasts } from "../toast/toasts";

/** A game open on the page, and the move its player has in hand. */
export interface OpenGame {
  readonly game: LiveGame;
  readonly moves: Moves;
}

/**
 * The games open on the page: one `LiveGame` for each game id, however many
 * components show it, with the move pending on it. A game's stream is closed once the work in hand is
 * done and nothing uses it, so a component that is unmounted and mounted
 * again at once, as React does in development, keeps the stream it had
 * rather than opening another.
 */
export interface Games {
  /** Starts using a game, opening it if it is not open. */
  readonly take: (gameId: bigint) => OpenGame;
  /** Stops one use of a game, taken earlier. */
  readonly release: (gameId: bigint) => void;
  /** The state of a game being used, or loading for one that is not. */
  readonly get: (gameId: bigint) => LiveGameState;
  /** The move pending on a game being used, or null. */
  readonly pending: (gameId: bigint) => PendingMove | null;
  /** Makes a move on a game being used. */
  readonly send: (gameId: bigint, move: Move) => void;
}

const LOADING: LiveGameState = { status: "loading" };

export function createGames(api: Api, toasts: Toasts, deps: LiveDeps): Games {
  const open = new Map<bigint, OpenGame & { users: number }>();

  return {
    take(gameId) {
      let entry = open.get(gameId);
      if (!entry) {
        const game = watchGame(api, gameId, deps);
        const moves = createMoves(api, gameId, game, toasts, deps);
        entry = { game, moves, users: 0 };
        open.set(gameId, entry);
      }
      entry.users++;
      return entry;
    },
    release(gameId) {
      const entry = open.get(gameId);
      if (!entry) return;
      entry.users--;
      queueMicrotask(() => {
        if (entry.users === 0 && open.get(gameId) === entry) {
          open.delete(gameId);
          entry.moves.close();
          entry.game.close();
        }
      });
    },
    get: (gameId) => open.get(gameId)?.game.get() ?? LOADING,
    pending: (gameId) => open.get(gameId)?.moves.get() ?? null,
    send(gameId, move) {
      open.get(gameId)?.moves.send(move);
    },
  };
}
