import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Hold } from "../live/display";
import { heldModel } from "./heldModel";
import { seatNames, type NameWords } from "./seatNames";
import { progressOf, tableModel, type TableModel } from "./tableModel";

/**
 * The table the page shows: the held trick's while a hold runs, else the
 * latest snapshot's. Null when the game is in no phase the table shows. The
 * table and what is announced of it both start here, so they cannot disagree.
 */
export function shownModel(
  snapshot: GameSnapshot,
  hold: Hold | null,
  words: NameWords,
): TableModel | null {
  const names = seatNames(
    progressOf(hold?.from ?? snapshot)?.seats ?? [],
    words,
  );
  return hold ? heldModel(hold, snapshot, names) : tableModel(snapshot, names);
}
