import { useCallback, useSyncExternalStore } from "react";
import { useServices } from "../app/services";
import type { LiveGameState } from "../live/liveGame";
import type { Move, PendingMove } from "../live/pendingMove";

/**
 * A game as the server last sent it. The game's stream is open while a
 * component uses this, and shared by every component that does.
 */
export function useGame(gameId: bigint): LiveGameState {
  const { games } = useServices();
  const subscribe = useCallback(
    (listener: () => void) => {
      const { game } = games.take(gameId);
      const unsubscribe = game.subscribe(listener);
      return () => {
        unsubscribe();
        games.release(gameId);
      };
    },
    [games, gameId],
  );
  return useSyncExternalStore(subscribe, () => games.get(gameId));
}

/**
 * The move the player has pending on a game, and the way to make one. The
 * game is held while a component uses this, as with `useGame`.
 */
export function useMoves(gameId: bigint): {
  readonly pending: PendingMove | null;
  readonly send: (move: Move) => void;
} {
  const { games } = useServices();
  const subscribe = useCallback(
    (listener: () => void) => {
      const { moves } = games.take(gameId);
      const unsubscribe = moves.subscribe(listener);
      return () => {
        unsubscribe();
        games.release(gameId);
      };
    },
    [games, gameId],
  );
  const pending = useSyncExternalStore(subscribe, () => games.pending(gameId));
  const send = useCallback(
    (move: Move) => {
      games.send(gameId, move);
    },
    [games, gameId],
  );
  return { pending, send };
}
