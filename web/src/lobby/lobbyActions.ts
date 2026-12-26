import { JoinOption, Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Games } from "../live/games";
import type { RoomAction } from "../live/roomActions";
import { progressOf } from "../table/tableModel";
import type { Toasts } from "../toast/toasts";

/** What the lobby has in hand on one game. */
export interface LobbyAction {
  readonly kind: "join" | "rejoin" | "delete";
  readonly gameId: bigint;
}

/**
 * Join, Rejoin and Delete from the lobby's cards. The lobby holds no game's
 * version, so each takes the game from the registry, which opens its
 * stream, and acts on the first snapshot: the snapshot, being newer than the
 * card, decides which call is made, if any. One action is in hand at a time,
 * from the press, or from confirming a deletion, until its call has answered
 * or it has ended without one. A plain object outside React, so that strict
 * mode runs nothing twice.
 */
export interface LobbyActions {
  /** The action in hand, or null. */
  readonly get: () => LobbyAction | null;
  /** The game whose deletion waits to be confirmed, or null. */
  readonly confirming: () => bigint | null;
  readonly subscribe: (listener: () => void) => () => void;
  /**
   * Resolves true when the page should go to the game: the person is
   * seated, or the game is locked and its page asks for the code.
   */
  readonly join: (gameId: bigint, name: string) => Promise<boolean>;
  readonly rejoin: (gameId: bigint, name: string) => Promise<boolean>;
  /**
   * Takes the game, so its snapshot is fetched while the dialog shows.
   * Nothing is in hand until `confirmDelete`.
   */
  readonly prepareDelete: (gameId: bigint, name: string) => void;
  readonly cancelDelete: () => void;
  readonly confirmDelete: () => Promise<void>;
  /**
   * Abandons whatever waits for a snapshot, and lets go of every game the
   * lobby still holds. Called when the lobby is left.
   */
  readonly cancel: () => void;
}

export function createLobbyActions(games: Games, toasts: Toasts): LobbyActions {
  let current: LobbyAction | null = null;
  // Whether the action in hand waits for its game's first snapshot, which
  // `cancel` abandons; once its call is out, it runs to its answer.
  let waiting = false;
  // Counts the cancels, so that an action awaiting a snapshot can tell it
  // was abandoned. Read through a function: it changes across an await.
  let era = 0;
  const cancelled = (started: number) => era !== started;
  let asking: {
    readonly gameId: bigint;
    readonly name: string;
    readonly stop: () => void;
  } | null = null;
  // Games kept after a Join or Rejoin led to them, so that the room takes
  // each before the lobby lets go and its stream is kept.
  const handedOver: bigint[] = [];
  const listeners = new Set<() => void>();

  const changed = () => {
    for (const listener of listeners) {
      listener();
    }
  };
  const begin = (action: LobbyAction) => {
    current = action;
    waiting = true;
    changed();
  };
  const finish = (gameId: bigint) => {
    current = null;
    waiting = false;
    changed();
    games.release(gameId);
  };
  // No snapshot was ever held, so the registry has no name to say it by.
  const deleted = (name: string) => {
    toasts.showNotice({ key: "gameDeleted", name });
  };

  const enter = async (
    kind: "join" | "rejoin",
    gameId: bigint,
    name: string,
  ): Promise<boolean> => {
    if (current) return false;
    const started = era;
    begin({ kind, gameId });
    games.take(gameId);
    const snapshot = await games.ready(gameId);
    // `cancel` has let go of the game already.
    if (cancelled(started)) return false;
    if (!snapshot) {
      deleted(name);
      finish(gameId);
      return false;
    }
    if (snapshot === "locked") {
      // The game's page asks for the code.
      current = null;
      waiting = false;
      changed();
      handedOver.push(gameId);
      return true;
    }
    const action = kind === "join" ? joinOf(snapshot) : rejoinOf(snapshot);
    if (action === "notJoinable") {
      toasts.showNotice({ key: "notJoinable", name: snapshot.name });
      finish(gameId);
      return false;
    }
    waiting = false;
    // A failure has been reported by the registry, with its toast.
    if (action && !(await games.run(gameId, action))) {
      finish(gameId);
      return false;
    }
    if (cancelled(started)) {
      finish(gameId);
      return false;
    }
    current = null;
    changed();
    handedOver.push(gameId);
    return true;
  };

  const stopAsking = () => {
    if (!asking) return null;
    const was = asking;
    asking = null;
    was.stop();
    changed();
    return was;
  };

  return {
    get: () => current,
    confirming: () => asking?.gameId ?? null,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    join: (gameId, name) => enter("join", gameId, name),
    rejoin: (gameId, name) => enter("rejoin", gameId, name),
    prepareDelete(gameId, name) {
      if (current || asking) return;
      const { game } = games.take(gameId);
      // Whether the registry has seen a snapshot, and so says itself that
      // the game was deleted.
      let seen = false;
      const check = () => {
        const state = game.get();
        if (state.status === "ready") {
          seen = true;
        } else if (state.status === "deleted" || state.status === "notFound") {
          stopAsking();
          if (state.status === "notFound" || !seen) deleted(name);
        } else if (state.status === "locked") {
          // Not the viewer's to delete: they have no seat in it.
          stopAsking();
        }
      };
      const unsubscribe = game.subscribe(check);
      asking = {
        gameId,
        name,
        stop() {
          unsubscribe();
          games.release(gameId);
        },
      };
      changed();
      check();
    },
    cancelDelete() {
      stopAsking();
    },
    async confirmDelete() {
      if (current || !asking) return;
      const { gameId, name } = asking;
      const started = era;
      // The dialog's hold passes to the action, so the stream is kept.
      games.take(gameId);
      stopAsking();
      begin({ kind: "delete", gameId });
      const snapshot = await games.ready(gameId);
      // `cancel` has let go of the game already.
      if (cancelled(started)) return;
      if (!snapshot) {
        // Deleted before any snapshot came: the registry had no name.
        deleted(name);
        finish(gameId);
        return;
      }
      if (snapshot === "locked") {
        finish(gameId);
        return;
      }
      waiting = false;
      await games.run(gameId, { kind: "delete" });
      finish(gameId);
    },
    cancel() {
      era++;
      stopAsking();
      // Letting go of the game closes its stream unless the page now
      // showing uses it, and ends the wait for its snapshot.
      if (current && waiting) {
        const { gameId } = current;
        current = null;
        waiting = false;
        changed();
        games.release(gameId);
      }
      for (const gameId of handedOver.splice(0)) {
        games.release(gameId);
      }
    },
  };
}

/**
 * The call that seats the viewer, as the snapshot says: none when they are
 * seated already, and "notJoinable" when no seat can be had.
 */
function joinOf(snapshot: GameSnapshot): RoomAction | null | "notJoinable" {
  if (snapshot.viewer && snapshot.viewer.seat !== Seat.SEAT_UNSPECIFIED) {
    return null;
  }
  if (snapshot.state.case === "pregame") {
    switch (snapshot.state.value.join) {
      case JoinOption.FREE_SEAT:
        return { kind: "join" };
      case JoinOption.AI_SEAT:
        return { kind: "takeAiSeat" };
      default:
        break;
    }
  }
  return "notJoinable";
}

/** The call that takes the viewer's seat back, or none when it cannot be. */
function rejoinOf(snapshot: GameSnapshot): RoomAction | null {
  return progressOf(snapshot)?.canTakeSeatBack
    ? { kind: "takeSeatBack" }
    : null;
}
