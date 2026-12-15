import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { useServices } from "../app/services";
import type { LobbyLists } from "../gen/nommie/v1/lobby_pb";
import {
  createLobbyActions,
  type LobbyAction,
  type LobbyActions,
} from "./lobbyActions";

/**
 * The lobby's lists, or null until they arrive. The lobby's stream is open
 * while a component uses this.
 */
export function useLobby(): LobbyLists | null {
  const { lobby } = useServices();
  const subscribe = useCallback(
    (listener: () => void) => {
      lobby.take();
      const unsubscribe = lobby.subscribe(listener);
      return () => {
        unsubscribe();
        lobby.release();
      };
    },
    [lobby],
  );
  return useSyncExternalStore(subscribe, lobby.get);
}

/**
 * The lobby's Join, Rejoin and Delete, made once for the page and
 * abandoned when it is left.
 */
export function useLobbyActions(): {
  readonly actions: LobbyActions;
  readonly current: LobbyAction | null;
  readonly confirming: bigint | null;
} {
  const { games, toasts } = useServices();
  const [actions] = useState(() => createLobbyActions(games, toasts));
  useEffect(
    () => () => {
      actions.cancel();
    },
    [actions],
  );
  const current = useSyncExternalStore(actions.subscribe, actions.get);
  const confirming = useSyncExternalStore(
    actions.subscribe,
    actions.confirming,
  );
  return { actions, current, confirming };
}
