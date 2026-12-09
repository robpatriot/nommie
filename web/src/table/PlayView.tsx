import { useRef } from "react";
import { useTranslations } from "use-intl";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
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
export function PlayView({ snapshot }: { snapshot: GameSnapshot }) {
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
  const model = tableModel(snapshot, seatNames(seats, words));

  return (
    <div className={styles.play}>
      <div className={styles.stage} ref={stage}>
        {model && space && <Stage model={model} space={space} />}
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

function Stage({ model, space }: { model: TableModel; space: Size }) {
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
        <Table model={model} layout={placed.layout} hand={placed.hand} />
      </div>
      <aside
        className={styles.side}
        style={
          placed.side === "beside" ? { width: SIDE_COLUMN_WIDTH } : undefined
        }
      >
        <div className={styles.card}>
          <GameStatus model={model} />
          <Scoreboard seats={model.seats} />
        </div>
      </aside>
    </div>
  );
}
