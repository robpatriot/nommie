import type { Clock } from "../live/clock";
import { movesBetween, movesOfRound, type TableMove } from "./moves";
import type { TableModel } from "./tableModel";

/** What the page shows of a game, as far as announcing it goes. */
export type ShownView =
  | { readonly kind: "setup" }
  | { readonly kind: "table"; readonly model: TableModel }
  | { readonly kind: "over" };

export interface Announcement {
  /** Each is new, so that the same words twice are announced twice. */
  readonly id: number;
  readonly moves: readonly (TableMove | { readonly kind: "gameOver" })[];
  /** Whose turn it is, or null while a hold names none. */
  readonly turn: { readonly name: string; readonly viewer: boolean } | null;
}

/** How long nothing must change before what happened is said. */
export const QUIET_MS = 400;
/** The longest the first thing that happened waits to be said. */
export const LONGEST_MS = 2000;

/**
 * Gathers what happens at a table into announcements. AI players move within
 * milliseconds of each other, and an announcement for each move would leave a
 * screen reader far behind the game, so a run of them is one announcement. It
 * waits for nothing once the viewer may act.
 */
export interface Announcer {
  /** Tells it what the page now shows. */
  readonly show: (view: ShownView) => void;
  readonly close: () => void;
}

export function createAnnouncer(
  clock: Clock,
  say: (announcement: Announcement) => void,
): Announcer {
  let last: ShownView | null = null;
  let id = 0;
  let moves: Announcement["moves"][number][] = [];
  let turn: Turn | null = null;
  // One turn is said once, though the table is drawn again during it.
  let saidTurn = "";
  let cancelQuiet: (() => void) | null = null;
  let cancelLongest: (() => void) | null = null;

  const stop = () => {
    cancelQuiet?.();
    cancelLongest?.();
    cancelQuiet = cancelLongest = null;
  };

  const flush = () => {
    stop();
    const next = turn && turn.key !== saidTurn ? turn : null;
    if (moves.length === 0 && !next) return;
    if (next) saidTurn = next.key;
    id += 1;
    say({
      id,
      moves,
      turn: next && { name: next.name, viewer: next.viewer },
    });
    moves = [];
  };

  return {
    show(view) {
      const happened = between(last, view);
      last = view;
      const before = turn?.key;
      turn = view.kind === "table" ? turnOf(view.model) : null;
      if (happened.length === 0 && turn?.key === before) return;
      moves.push(...happened);
      const unsaid = turn !== null && turn.key !== saidTurn;
      if (moves.length === 0 && !unsaid) {
        stop();
      } else if (unsaid && turn?.viewer) {
        flush();
      } else {
        cancelQuiet?.();
        cancelQuiet = clock.setTimeout(flush, QUIET_MS);
        cancelLongest ??= clock.setTimeout(flush, LONGEST_MS);
      }
    },
    close: stop,
  };
}

function between(
  before: ShownView | null,
  after: ShownView,
): Announcement["moves"] {
  if (before?.kind === "table" && after.kind === "over") {
    return [{ kind: "gameOver" }];
  }
  if (after.kind !== "table") return [];
  switch (before?.kind) {
    case "table":
      return movesBetween(before.model, after.model);
    case "setup":
      return movesOfRound(after.model);
    default:
      // The page has just opened on a game under way.
      return [];
  }
}

interface Turn {
  /** Names the turn within the game: a seat acts once in each trick. */
  readonly key: string;
  readonly name: string;
  readonly viewer: boolean;
}

/**
 * Whose turn the table shows. A viewer who may lead through a held trick has
 * the next trick's, which is the same turn once the hold ends.
 */
function turnOf(model: TableModel): Turn | null {
  const leads = model.held === "trick" && model.playable !== null;
  const seat = leads ? model.viewer : model.toAct;
  if (!seat) return null;
  const trick = model.trick.number + (leads ? 1 : 0);
  return {
    key: [model.round, model.phase, trick, seat.seat].join("/"),
    name: seat.name.name,
    viewer: seat.viewer,
  };
}
