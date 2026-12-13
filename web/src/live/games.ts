import type { Api } from "../api/client";
import {
  createDisplay,
  type Display,
  type Displayed,
  type PauseSettings,
} from "./display";
import { watchGame, type LiveGame, type LiveGameState } from "./liveGame";
import type { LiveDeps } from "./liveStream";
import {
  createMoves,
  type Move,
  type Moves,
  type PendingMove,
} from "./pendingMove";
import {
  createRoomActions,
  type RoomAction,
  type RoomActions,
} from "./roomActions";
import type { Toasts } from "../toast/toasts";

/**
 * A game open on the page, the moment of it the page shows, and the move
 * and the room action its viewer has in hand.
 */
export interface OpenGame {
  readonly game: LiveGame;
  readonly display: Display;
  readonly moves: Moves;
  readonly actions: RoomActions;
}

/**
 * The games open on the page: one `LiveGame` for each game id, however many
 * components show it, with the move and the room action pending on it. When
 * a game open here is deleted by anyone but the viewer, a notice says so,
 * once. A game's stream is closed once the work in hand is done and nothing
 * uses it, so a component that is unmounted and mounted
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
  /** What the page shows of a game being used, or loading for one that is not. */
  readonly displayed: (gameId: bigint) => Displayed;
  /** Ends the hold on a game being used, if one is running. */
  readonly endHold: (gameId: bigint) => void;
  /** The move pending on a game being used, or null. */
  readonly pending: (gameId: bigint) => PendingMove | null;
  /**
   * Makes a move on a game being used. The viewer's own move ends any hold
   * first, so the move is drawn on the latest state.
   */
  readonly send: (gameId: bigint, move: Move) => void;
  /** The room action in hand on a game being used, or null. */
  readonly action: (gameId: bigint) => RoomAction | null;
  /** Starts a room action on a game being used: `RoomActions.run`. */
  readonly run: (gameId: bigint, action: RoomAction) => Promise<boolean>;
}

const LOADING: LiveGameState = { status: "loading" };
const LOADING_DISPLAYED: Displayed = { state: LOADING, hold: null };

export function createGames(
  api: Api,
  toasts: Toasts,
  deps: LiveDeps,
  pauses: PauseSettings,
): Games {
  const open = new Map<
    bigint,
    OpenGame & { users: number; stopNotice: () => void }
  >();

  return {
    take(gameId) {
      let entry = open.get(gameId);
      if (!entry) {
        const game = watchGame(api, gameId, deps);
        const display = createDisplay(game, deps, pauses);
        const moves = createMoves(api, gameId, game, toasts, deps);
        const actions = createRoomActions(api, gameId, game, toasts);
        const stopNotice = noticeDeletion(game, actions, toasts);
        entry = { game, display, moves, actions, stopNotice, users: 0 };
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
          entry.stopNotice();
          entry.actions.close();
          entry.moves.close();
          entry.display.close();
          entry.game.close();
        }
      });
    },
    get: (gameId) => open.get(gameId)?.game.get() ?? LOADING,
    displayed: (gameId) => open.get(gameId)?.display.get() ?? LOADING_DISPLAYED,
    endHold(gameId) {
      open.get(gameId)?.display.endHold();
    },
    pending: (gameId) => open.get(gameId)?.moves.get() ?? null,
    send(gameId, move) {
      const entry = open.get(gameId);
      entry?.display.endHold();
      entry?.moves.send(move);
    },
    action: (gameId) => open.get(gameId)?.actions.get() ?? null,
    run: (gameId, action) =>
      open.get(gameId)?.actions.run(action) ?? Promise.resolve(false),
  };
}

/**
 * Raises the notice that a game was deleted when its stream says so, unless
 * the viewer's own leave or delete removed it. Raised here, outside React,
 * so that it is raised once however often a component mounts.
 */
function noticeDeletion(
  game: LiveGame,
  actions: RoomActions,
  toasts: Toasts,
): () => void {
  let name: string | null = null;
  return game.subscribe(() => {
    const state = game.get();
    if (state.status === "ready") {
      name = state.game.name;
    } else if (
      state.status === "deleted" &&
      name !== null &&
      !actions.removedByViewer()
    ) {
      toasts.showNotice({ key: "gameDeleted", name });
      name = null;
    }
  });
}
