import { useId, type CSSProperties } from "react";
import { useTranslations } from "use-intl";
import { cardKey } from "./cards";
import { METRICS, placeTrick, trickBoxSize, type Position } from "./layout";
import { PlayerName } from "./PlayerName";
import { PlayingCard } from "./PlayingCard";
import type { TableModel } from "./tableModel";
import { trickJitter } from "./trickJitter";
import styles from "./LastTrickPanel.module.css";

/** The width of the panel's cards, in pixels. */
const CARD_WIDTH = 56;
/** The room a name has beside the trick, on the left and on the right. */
const SIDE_LABEL = 80;
/** The room a name has above and below the trick, space around it included. */
const LINE_LABEL = 32;

/**
 * The round's completed trick before the one on the table, laid out as it
 * was on the table, with each card's player named on its side and the card
 * that won it marked. Shown while a round is played, holds included.
 */
export function LastTrickPanel({ model }: { model: TableModel }) {
  const t = useTranslations("table.lastTrick");
  const titleId = useId();
  if (model.phase !== "playing") return null;
  const trick = model.previousTrick;

  return (
    <section className={styles.panel} aria-labelledby={titleId}>
      <h2 className={styles.title} id={titleId}>
        {t("title")}
      </h2>
      {trick ? (
        <LastTrick model={model} trick={trick} />
      ) : (
        <p className={styles.none}>{t("none")}</p>
      )}
    </section>
  );
}

function LastTrick({
  model,
  trick,
}: {
  model: TableModel;
  trick: NonNullable<TableModel["previousTrick"]>;
}) {
  const box = trickBoxSize("cross", CARD_WIDTH);
  const placed = placeTrick(
    "cross",
    CARD_WIDTH,
    box,
    trick.plays.map((play) => play.position),
    trickJitter(model.round, trick.number),
  );
  const card = { width: CARD_WIDTH, height: CARD_WIDTH * METRICS.cardHeight };
  const width = box.width + 2 * SIDE_LABEL;
  // Nothing is beside the names above and below, so they have the whole width.
  const labels: Readonly<Record<Position, CSSProperties>> = {
    top: { left: 0, top: 0, width, height: LINE_LABEL },
    bottom: {
      left: 0,
      top: LINE_LABEL + box.height,
      width,
      height: LINE_LABEL,
    },
    left: {
      left: 0,
      top: LINE_LABEL,
      width: SIDE_LABEL,
      height: box.height,
    },
    right: {
      left: SIDE_LABEL + box.width,
      top: LINE_LABEL,
      width: SIDE_LABEL,
      height: box.height,
    },
  };

  return (
    <ol
      className={styles.trick}
      style={{
        width,
        height: box.height + 2 * LINE_LABEL,
      }}
    >
      {trick.plays.map((play, i) => {
        const at = placed[i];
        const seat = model.seats.find((each) => each.seat === play.seat);
        if (!at || !seat) return null;
        return (
          <li key={cardKey(play.card)}>
            <PlayingCard
              card={play.card}
              winning={play.winning}
              style={{
                ...card,
                left: SIDE_LABEL + at.x,
                top: LINE_LABEL + at.y,
                zIndex: at.z,
              }}
            />
            <span className={styles.name} style={labels[play.position]}>
              <PlayerName
                seat={seat}
                stacked={play.position === "left" || play.position === "right"}
              />
            </span>
          </li>
        );
      })}
    </ol>
  );
}
