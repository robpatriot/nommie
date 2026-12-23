import type { Api } from "../api/client";
import { toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import type { AiDifficulty, Seat } from "../gen/nommie/v1/game_pb";
import type { Toasts } from "../toast/toasts";
import type { LiveGame } from "./liveGame";

/** Something a person does to a game's table, as against a move in a round. */
export type RoomAction =
  | { readonly kind: "join" }
  | { readonly kind: "takeAiSeat" }
  | { readonly kind: "leave" }
  | { readonly kind: "takeSeatBack" }
  | { readonly kind: "setReady"; readonly ready: boolean }
  | {
      readonly kind: "addAi";
      readonly personality: string;
      readonly difficulty: AiDifficulty;
    }
  | {
      readonly kind: "changeAi";
      readonly seat: Seat;
      readonly personality: string;
      readonly difficulty: AiDifficulty;
    }
  | { readonly kind: "removeAi"; readonly seat: Seat }
  | { readonly kind: "removePlayer"; readonly userId: bigint }
  | { readonly kind: "start" }
  | { readonly kind: "rename"; readonly name: string }
  | { readonly kind: "delete" };

/**
 * The one room action a person may have in hand for a game. Unlike a move,
 * it is neither laid over the game nor sent again: these actions are
 * deliberate and rare, and one repeated by itself after an outage would
 * surprise. A failure ends it at once with an error toast. A success keeps
 * it in hand until the game shows a version at or past the one the server
 * answered, so its button is never live again over the state it changed.
 */
export interface RoomActions {
  /** The action in hand, or null. */
  readonly get: () => RoomAction | null;
  readonly subscribe: (listener: () => void) => () => void;
  /**
   * Starts an action on the latest version held. Resolves true when the
   * call succeeded, false when it failed or was not started because
   * another is in hand or no game is held.
   */
  readonly run: (action: RoomAction) => Promise<boolean>;
  /** Whether the viewer's own leave or delete is in hand or has removed the game. */
  readonly removedByViewer: () => boolean;
  readonly close: () => void;
}

export function createRoomActions(
  api: Api,
  gameId: bigint,
  game: LiveGame,
  toasts: Toasts,
): RoomActions {
  let current: RoomAction | null = null;
  // The version the stream must reach before the action in hand ends.
  let awaited: bigint | null = null;
  let removing = false;
  const listeners = new Set<() => void>();
  const stop = new AbortController();
  // Read through a function: `close` changes it while `run` awaits.
  const stopped = () => stop.signal.aborted;

  const end = () => {
    current = null;
    awaited = null;
    for (const listener of listeners) {
      listener();
    }
  };

  /** Whether the game has caught up with the action's answer, or is gone. */
  const caughtUp = () => {
    const state = game.get();
    return (
      awaited === null ||
      state.status !== "ready" ||
      state.game.version >= awaited
    );
  };

  const unsubscribe = game.subscribe(() => {
    if (current && awaited !== null && caughtUp()) {
      end();
    }
  });

  /** Makes the call, and returns the version it answered, if any. */
  const call = async (
    action: RoomAction,
    version: bigint,
  ): Promise<{ version: bigint | null; removed: boolean }> => {
    const options = { signal: stop.signal };
    const request = { gameId, version };
    const answered = (response: { version: bigint }) => ({
      version: response.version,
      removed: false,
    });
    switch (action.kind) {
      case "join":
        return answered(await api.game.joinGame(request, options));
      case "takeAiSeat":
        return answered(await api.game.takeAISeat(request, options));
      case "leave": {
        const response = await api.game.leaveGame(request, options);
        return response.deleted
          ? { version: null, removed: true }
          : answered(response);
      }
      case "takeSeatBack":
        return answered(await api.game.takeSeatBack(request, options));
      case "setReady":
        return answered(
          await api.game.setReady({ ...request, ready: action.ready }, options),
        );
      case "addAi":
        return answered(
          await api.game.addAI(
            {
              ...request,
              personality: action.personality,
              difficulty: action.difficulty,
            },
            options,
          ),
        );
      case "changeAi":
        return answered(
          await api.game.changeAI(
            {
              ...request,
              seat: action.seat,
              personality: action.personality,
              difficulty: action.difficulty,
            },
            options,
          ),
        );
      case "removeAi":
        return answered(
          await api.game.removeAI({ ...request, seat: action.seat }, options),
        );
      case "removePlayer":
        return answered(
          await api.game.removePlayer(
            { ...request, userId: action.userId },
            options,
          ),
        );
      case "start":
        return answered(await api.game.startGame(request, options));
      case "rename":
        return answered(
          await api.game.renameGame({ ...request, name: action.name }, options),
        );
      case "delete":
        await api.game.deleteGame(request, options);
        return { version: null, removed: true };
    }
  };

  return {
    get: () => current,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    async run(action) {
      const state = game.get();
      if (current || stopped() || state.status !== "ready") {
        return false;
      }
      current = action;
      removing = action.kind === "leave" || action.kind === "delete";
      for (const listener of listeners) {
        listener();
      }
      try {
        const answer = await call(action, state.game.version);
        if (stopped()) return false;
        removing = answer.removed;
        awaited = answer.version;
        if (caughtUp()) {
          end();
        }
        return true;
      } catch (reason) {
        if (stopped()) return false;
        removing = false;
        const error = toApiError(reason, newTraceId());
        // Signed out: the session reacts, and says so itself.
        if (error.code !== "UNAUTHENTICATED") {
          toasts.showError(error);
        }
        end();
        return false;
      }
    },
    removedByViewer: () => removing,
    close() {
      stop.abort();
      unsubscribe();
      current = null;
      awaited = null;
    },
  };
}
