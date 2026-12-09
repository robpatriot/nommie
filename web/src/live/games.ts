import type { Api } from "../api/client";
import { watchGame, type LiveGame, type LiveGameState } from "./liveGame";
import type { LiveDeps } from "./liveStream";

/**
 * The games open on the page: one `LiveGame` for each game id, however many
 * components show it. A game's stream is closed once the work in hand is
 * done and nothing uses it, so a component that is unmounted and mounted
 * again at once, as React does in development, keeps the stream it had
 * rather than opening another.
 */
export interface Games {
  /** Starts using a game, opening it if it is not open. */
  readonly take: (gameId: bigint) => LiveGame;
  /** Stops one use of a game, taken earlier. */
  readonly release: (gameId: bigint) => void;
  /** The state of a game being used, or loading for one that is not. */
  readonly get: (gameId: bigint) => LiveGameState;
}

const LOADING: LiveGameState = { status: "loading" };

export function createGames(api: Api, deps: LiveDeps): Games {
  const open = new Map<bigint, { game: LiveGame; users: number }>();

  return {
    take(gameId) {
      let entry = open.get(gameId);
      if (!entry) {
        entry = { game: watchGame(api, gameId, deps), users: 0 };
        open.set(gameId, entry);
      }
      entry.users++;
      return entry.game;
    },
    release(gameId) {
      const entry = open.get(gameId);
      if (!entry) return;
      entry.users--;
      queueMicrotask(() => {
        if (entry.users === 0 && open.get(gameId) === entry) {
          open.delete(gameId);
          entry.game.close();
        }
      });
    },
    get: (gameId) => open.get(gameId)?.game.get() ?? LOADING,
  };
}
