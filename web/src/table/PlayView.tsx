import { useEffect, useRef, type ReactNode } from "react";
import { useTranslations } from "use-intl";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Hold } from "../live/display";
import type { Move, PendingMove } from "../live/pendingMove";
import { ActionPanel } from "./ActionPanel";
import { heldModel } from "./heldModel";
import { LastTrickPanel } from "./LastTrickPanel";
import { withPending } from "./withPending";
import type { Size } from "./layout";
import { GameStatus } from "./GameStatus";
import { Scoreboard } from "./Scoreboard";
import { seatNames, type NameWords } from "./seatNames";
import { Table } from "./Table";
import { progressOf, tableModel, type TableModel } from "./tableModel";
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

/** Keys that move the focus or modify another key: they end no hold. */
const QUIET_KEYS = new Set(["Tab", "Shift", "Control", "Alt", "Meta"]);

/**
 * A game in play: the table, with a card beside it or below it saying whose
 * turn it is, the round's facts and the scores. Empty when the game is not
 * in a phase the table shows. The stage and its column are drawn either
 * way, so that they are measured from the first render and a later
 * snapshot can be shown in them.
 *
 * While a completed trick is held, the table shows that moment rather than
 * the latest snapshot. A press or a key ends the hold and still does what
 * it was for; moving the focus and browser shortcuts do not.
 */
export function PlayView({
  snapshot,
  hold = null,
  onEndHold = () => undefined,
  pending = null,
  onMove = () => undefined,
  actions = null,
  confirm = true,
}: {
  /** The latest snapshot of the game. */
  snapshot: GameSnapshot;
  /** The completed trick held on the table, if any. */
  hold?: Hold | null;
  onEndHold?: () => void;
  /** The viewer's move the server has not yet shown, if any. */
  pending?: PendingMove | null;
  onMove?: (move: Move) => void;
  /** What the room draws at the foot of the side column, if anything. */
  actions?: ReactNode;
  /** Whether a card is chosen first and played by the strip's button. */
  confirm?: boolean;
}) {
  const words = useNameWords();
  const stage = useRef<HTMLDivElement>(null);
  const column = useRef<HTMLDivElement>(null);
  const stageSize = useElementSize(stage);
  const columnSize = useElementSize(column);
  // The column's width, which the page's width caps, and the stage's height.
  const space =
    stageSize && columnSize
      ? { width: columnSize.width, height: stageSize.height }
      : null;

  const shown = hold?.from ?? snapshot;
  const names = seatNames(progressOf(shown)?.seats ?? [], words);
  let model: TableModel | null;
  let laid: PendingMove | null = null;
  if (hold) {
    model = heldModel(hold, snapshot, names);
  } else {
    const served = tableModel(snapshot, names);
    // A move is laid over the game it was made on, and no other.
    laid = pending?.basedOn === snapshot.version ? pending : null;
    model = served && withPending(served, laid?.move ?? null);
  }

  const holding = hold !== null;
  useEffect(() => {
    if (!holding) return;
    const onPointerDown = () => {
      onEndHold();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        QUIET_KEYS.has(event.key) ||
        event.ctrlKey ||
        event.altKey ||
        event.metaKey
      ) {
        return;
      }
      onEndHold();
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [holding, onEndHold]);

  return (
    <div className={styles.play}>
      <div className={styles.stage} ref={stage}>
        <div className={styles.column} ref={column}>
          {model && space && (
            <Stage
              gameId={snapshot.gameId}
              model={model}
              space={space}
              pending={laid}
              onMove={onMove}
              actions={actions}
              confirm={confirm}
            />
          )}
        </div>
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
  gameId,
  model,
  space,
  pending,
  onMove,
  actions,
  confirm,
}: {
  gameId: bigint;
  model: TableModel;
  space: Size;
  pending: PendingMove | null;
  onMove: (move: Move) => void;
  actions: ReactNode;
  confirm: boolean;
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
          confirm={confirm}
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
        <LastTrickPanel model={model} />
        <ActionPanel
          key={model.round}
          model={model}
          pending={pending}
          onMove={onMove}
          stacked={placed.layout.table === "stacked"}
        />
        <div className={styles.card}>
          <GameStatus gameId={gameId} model={model} />
          <Scoreboard seats={model.seats} rounds={model.completed} />
        </div>
        {actions}
      </aside>
    </div>
  );
}
