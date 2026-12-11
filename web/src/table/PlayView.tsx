import { useRef } from "react";
import { useTranslations } from "use-intl";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Move, PendingMove } from "../live/pendingMove";
import { ActionPanel } from "./ActionPanel";
import { withPending } from "./withPending";
import type { Size } from "./layout";
import { GameStatus } from "./GameStatus";
import { Scoreboard } from "./Scoreboard";
import { seatNames, type NameWords } from "./seatNames";
import { Table } from "./Table";
import { tableModel, type TableModel } from "./tableModel";
import { useElementSize } from "./useElementSize";
import { SIDE_COLUMN_WIDTH, useTableLayout } from "./useTableLayout";
import styles from "./PlayView.module.css";

/** The seats' names, in the viewer's language. */
export function useNameWords(): NameWords {
  const t = useTranslations("table");
  return {
    aiName: (seat) => t("aiName", { seat: String(seat) }),
    aiFor: (name) => t("aiFor", { name }),
    repeated: (name, count) => t("repeated", { name, count }),
  };
}

/**
 * A game in play: the table, with a card beside it or below it saying whose
 * turn it is, the round's facts and the scores. Empty when the game is not
 * in a phase the table shows. The stage is drawn either way, so that it is
 * measured from the first render and a later snapshot can be shown in it.
 */
export function PlayView({
  snapshot,
  pending = null,
  onMove = () => undefined,
}: {
  snapshot: GameSnapshot;
  /** The viewer's move the server has not yet shown, if any. */
  pending?: PendingMove | null;
  onMove?: (move: Move) => void;
}) {
  const words = useNameWords();
  const stage = useRef<HTMLDivElement>(null);
  const space = useElementSize(stage);

  const state = snapshot.state;
  const seats =
    state.case === "bidding" ||
    state.case === "trumpSelection" ||
    state.case === "playing"
      ? (state.value.game?.seats ?? [])
      : [];
  const served = tableModel(snapshot, seatNames(seats, words));
  // A move is laid over the game it was made on, and no other.
  const laid = pending?.basedOn === snapshot.version ? pending : null;
  const model = served && withPending(served, laid?.move ?? null);

  return (
    <div className={styles.play}>
      <div className={styles.stage} ref={stage}>
        {model && space && (
          <Stage model={model} space={space} pending={laid} onMove={onMove} />
        )}
      </div>
    </div>
  );
}

/**
 * The space between the table's frame and the table: a share of the width,
 * between a least and a most, so that a narrow screen gives little of its
 * width to the frame.
 */
export function frameInset(width: number): number {
  return Math.min(Math.max(width * 0.03, 8), 24);
}

/** The frame's border, which the layout leaves room for as well. */
const FRAME_BORDER = 1;

function Stage({
  model,
  space,
  pending,
  onMove,
}: {
  model: TableModel;
  space: Size;
  pending: PendingMove | null;
  onMove: (move: Move) => void;
}) {
  const inset = frameInset(space.width);
  const around = 2 * (inset + FRAME_BORDER);
  const placed = useTableLayout(
    { width: space.width - around, height: space.height - around },
    model.hand,
    model.round,
  );

  return (
    <div className={placed.side === "beside" ? styles.beside : styles.below}>
      <div
        className={styles.frame}
        style={{
          padding: inset,
          borderWidth: FRAME_BORDER,
          borderRadius: inset * 1.7,
        }}
      >
        <Table
          model={model}
          layout={placed.layout}
          hand={placed.hand}
          pending={pending}
          onPlay={(card) => {
            onMove({ kind: "card", card });
          }}
        />
      </div>
      <aside
        className={styles.side}
        style={
          placed.side === "beside" ? { width: SIDE_COLUMN_WIDTH } : undefined
        }
      >
        <ActionPanel
          key={model.round}
          model={model}
          pending={pending}
          onMove={onMove}
        />
        <div className={styles.card}>
          <GameStatus model={model} />
          <Scoreboard seats={model.seats} />
        </div>
      </aside>
    </div>
  );
}
