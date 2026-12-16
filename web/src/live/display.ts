import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { LiveGame, LiveGameState } from "./liveGame";
import type { LiveDeps } from "./liveStream";

/** When a completed trick is held on the table, and for how long. */
export interface PauseSettings {
  /** The length of a pause. 0 means no pause anywhere. */
  readonly seconds: number;
  readonly betweenTricks: boolean;
  readonly endOfRound: boolean;
}

export const DEFAULT_PAUSES: PauseSettings = {
  seconds: 2,
  betweenTricks: true,
  endOfRound: true,
};

/** A completed trick being held on the table. */
export interface Hold {
  readonly kind: "trick" | "round";
  /** The snapshot that started the hold. It holds the trick shown. */
  readonly from: GameSnapshot;
  /** The snapshot the page was up to date on when the hold began. */
  readonly before: GameSnapshot;
}

/** What the page shows of a game: its state, and a hold if one runs. */
export interface Displayed {
  readonly state: LiveGameState;
  readonly hold: Hold | null;
}

/**
 * The moment of a game the page shows. It follows the game's latest state,
 * except that a trick that has just completed is held on the table for a
 * pause first. The pause is the page's own: the game goes on meanwhile, and
 * the state it holds stays the latest.
 */
export interface Display {
  readonly get: () => Displayed;
  readonly subscribe: (listener: () => void) => () => void;
  /** Ends a hold, if one is running. */
  readonly endHold: () => void;
  readonly close: () => void;
}

export function createDisplay(
  game: LiveGame,
  deps: LiveDeps,
  /** The pauses in force: read as each snapshot arrives. */
  pausesNow: () => PauseSettings,
): Display {
  let latest = game.get();
  let hold: Hold | null = null;
  let cancelTimer: (() => void) | null = null;
  let displayed: Displayed = { state: latest, hold };
  const listeners = new Set<() => void>();

  const publish = () => {
    // A new object only on a change: React compares what `get` returns.
    displayed = { state: latest, hold };
    for (const listener of listeners) {
      listener();
    }
  };

  const stopHold = () => {
    cancelTimer?.();
    cancelTimer = null;
    hold = null;
  };

  const unsubscribe = game.subscribe(() => {
    const next = game.get();
    if (next === latest) return;
    const previous = latest;
    latest = next;
    if (next.status !== "ready") {
      stopHold();
    } else if (!hold && previous.status === "ready") {
      // Measured from the snapshot the page was up to date on. A snapshot
      // that arrives during a hold changes nothing until the hold ends.
      const pauses = pausesNow();
      const kind = holdFor(previous.game, next.game, pauses);
      if (kind) {
        hold = { kind, from: next.game, before: previous.game };
        cancelTimer = deps.clock.setTimeout(() => {
          cancelTimer = null;
          endHold();
        }, pauses.seconds * 1000);
      }
    }
    publish();
  });

  const endHold = () => {
    if (!hold) return;
    stopHold();
    publish();
  };

  return {
    get: () => displayed,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    endHold,
    close() {
      unsubscribe();
      stopHold();
      listeners.clear();
    },
  };
}

/**
 * The hold a new snapshot starts, given the one the page was up to date
 * on, or null. Pure.
 *
 * A trick is held only when exactly one has completed since: a spectator
 * who has fallen further behind goes straight to the latest, rather than
 * watch each missed trick again.
 */
export function holdFor(
  before: GameSnapshot,
  next: GameSnapshot,
  pauses: PauseSettings,
): Hold["kind"] | null {
  if (pauses.seconds <= 0 || before.state.case !== "playing") return null;
  const was = before.state.value;
  const wasRound = was.round;
  if (!wasRound) return null;

  if (
    pauses.betweenTricks &&
    next.state.case === "playing" &&
    next.state.value.round?.number === wasRound.number &&
    next.state.value.tricks.length === was.tricks.length + 1
  ) {
    return "trick";
  }

  if (!pauses.endOfRound || was.tricks.length !== wasRound.handSize - 1) {
    return null;
  }
  const state = next.state;
  const progress =
    state.case === "bidding" ||
    state.case === "trumpSelection" ||
    state.case === "finished" ||
    (state.case === "playing" && state.value.tricks.length === 0)
      ? state.value.game
      : undefined;
  return progress?.completed.length === wasRound.number && progress.lastTrick
    ? "round"
    : null;
}
