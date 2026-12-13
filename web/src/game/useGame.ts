import { useCallback, useSyncExternalStore } from "react";
import { useServices } from "../app/services";
import type { Displayed } from "../live/display";
import type { Move, PendingMove } from "../live/pendingMove";
import type { RoomAction } from "../live/roomActions";

/**
 * What the page shows of a game: its latest state, and the completed trick
 * held on the table, if any, with the way to end that hold. The game's
 * stream is open while a component uses this, and shared by every component
 * that does.
 */
export function useDisplayed(gameId: bigint): {
  readonly displayed: Displayed;
  readonly endHold: () => void;
} {
  const { games } = useServices();
  const subscribe = useCallback(
    (listener: () => void) => {
      const { display } = games.take(gameId);
      const unsubscribe = display.subscribe(listener);
      return () => {
        unsubscribe();
        games.release(gameId);
      };
    },
    [games, gameId],
  );
  const displayed = useSyncExternalStore(subscribe, () =>
    games.displayed(gameId),
  );
  const endHold = useCallback(() => {
    games.endHold(gameId);
  }, [games, gameId]);
  return { displayed, endHold };
}

/**
 * The move the player has pending on a game, and the way to make one. The
 * game is held while a component uses this, as with `useDisplayed`.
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

/**
 * The room action the viewer has in hand on a game, and the way to start
 * one. The game is held while a component uses this, as with `useDisplayed`.
 */
export function useActions(gameId: bigint): {
  readonly action: RoomAction | null;
  readonly run: (action: RoomAction) => Promise<boolean>;
} {
  const { games } = useServices();
  const subscribe = useCallback(
    (listener: () => void) => {
      const { actions } = games.take(gameId);
      const unsubscribe = actions.subscribe(listener);
      return () => {
        unsubscribe();
        games.release(gameId);
      };
    },
    [games, gameId],
  );
  const action = useSyncExternalStore(subscribe, () => games.action(gameId));
  const run = useCallback(
    (next: RoomAction) => games.run(gameId, next),
    [games, gameId],
  );
  return { action, run };
}
