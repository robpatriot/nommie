import { useCallback, useSyncExternalStore } from "react";
import { useServices } from "../app/services";
import type { LiveGameState } from "../live/liveGame";

/**
 * A game as the server last sent it. The game's stream is open while a
 * component uses this, and shared by every component that does.
 */
export function useGame(gameId: bigint): LiveGameState {
  const { games } = useServices();
  const subscribe = useCallback(
    (listener: () => void) => {
      const game = games.take(gameId);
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
