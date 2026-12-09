import type { CSSProperties } from "react";
import { useTranslations } from "use-intl";
import type { Card } from "../gen/nommie/v1/game_pb";
import { cardKey, sameCard, trumpSuit } from "./cards";
import { placeTrick, type Rect, type TableLayout } from "./layout";
import { PlayingCard, suitSymbol } from "./PlayingCard";
import { SeatPlate } from "./SeatPlate";
import type { TableModel } from "./tableModel";
import { trickJitter } from "./trickJitter";
import styles from "./Table.module.css";

function place(rect: Rect): CSSProperties {
  return {
    left: rect.x,
    top: rect.y,
    width: rect.width,
    height: rect.height,
  };
}

/**
 * The seats, the trick and the viewer's hand, each where the layout puts
 * it. It draws what it is given and decides nothing.
 */
export function Table({
  model,
  layout,
  hand,
}: {
  model: TableModel;
  layout: TableLayout;
  /** The hand's cards, in the order of the layout's places for them. */
  hand: readonly Card[];
}) {
  const t = useTranslations("table");
  const card = { width: layout.cardWidth, height: layout.cardHeight };
  const box = layout.trickBox;
  const trick = placeTrick(
    layout.trick,
    layout.cardWidth,
    box,
    model.trick.plays.map((play) => play.position),
    trickJitter(model.round, model.trick.number),
  );

  return (
    <div
      className={styles.table}
      style={{ width: layout.size.width, height: layout.size.height }}
    >
      <ul className={styles.list} aria-label={t("seats")}>
        {model.seats.map((seat) => (
          <SeatPlate
            key={seat.seat}
            seat={seat}
            style={place(layout.seats[seat.position])}
          />
        ))}
      </ul>

      <div className={styles.trickArea} style={place(layout.trickArea)}>
        <Pills model={model} layout={layout} />
        <ol
          className={styles.list}
          aria-label={t("trick")}
          style={place({
            ...box,
            x: box.x - layout.trickArea.x,
            y: box.y - layout.trickArea.y,
          })}
        >
          {model.trick.plays.map((play, i) => {
            const at = trick[i];
            if (!at) return null;
            const name = model.seats.find((seat) => seat.seat === play.seat)
              ?.name.name;
            return (
              <li key={cardKey(play.card)}>
                <PlayingCard
                  card={play.card}
                  style={{ ...card, left: at.x, top: at.y, zIndex: at.z }}
                />
                {at.label && (
                  <span className={styles.label} style={place(at.label)}>
                    {name}
                  </span>
                )}
              </li>
            );
          })}
        </ol>
      </div>

      {layout.hand && (
        <ul
          className={styles.list}
          aria-label={t("hand")}
          style={place(layout.hand.area)}
        >
          {hand.map((each, i) => {
            const at = layout.hand?.cards[i];
            if (!at) return null;
            const area = layout.hand?.area ?? { x: 0, y: 0 };
            return (
              <li key={cardKey(each)}>
                <PlayingCard
                  card={each}
                  dimmed={
                    model.playable !== null &&
                    !model.playable.some((playable) => sameCard(playable, each))
                  }
                  style={{
                    ...card,
                    left: at.x - area.x,
                    top: at.y - area.y,
                    zIndex: at.z,
                  }}
                />
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

/**
 * The bids against the cards dealt, and the trump, in the trick area's top
 * corners. Each says in full what it shows in short.
 */
function Pills({ model, layout }: { model: TableModel; layout: TableLayout }) {
  const t = useTranslations("table");
  const area = layout.trickArea;
  const within = (rect: Rect): CSSProperties =>
    place({ ...rect, x: rect.x - area.x, y: rect.y - area.y });
  const bids = t("bids", { bids: model.bidsMade, tricks: model.handSize });
  const suit = model.trump === null ? null : trumpSuit(model.trump);
  const trump =
    model.trump === null
      ? t("trumpsUndecided")
      : suit === null
        ? t("noTrumps")
        : t("trumps", { suit });

  return (
    <>
      <span
        className={styles.pill}
        role="img"
        aria-label={bids}
        title={bids}
        style={within(layout.pills.bids)}
      >
        <span aria-hidden="true">
          {model.bidsMade}/{model.handSize}
        </span>
      </span>
      <span
        className={[styles.pill, styles.trump].join(" ")}
        role="img"
        aria-label={trump}
        title={trump}
        data-suit={suit ?? undefined}
        style={within(layout.pills.trump)}
      >
        <span aria-hidden="true">
          {model.trump === null
            ? "\u2014"
            : suit === null
              ? t("noTrumpsShort")
              : suitSymbol(suit)}
        </span>
      </span>
    </>
  );
}
