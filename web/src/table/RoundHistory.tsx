import { useEffect, useId, useRef } from "react";
import { useTranslations } from "use-intl";
import type { Seat } from "../gen/nommie/v1/game_pb";
import { trumpSuit } from "./cards";
import { PlayerName } from "./PlayerName";
import { suitSymbol } from "./PlayingCard";
import type { HistoryCell, HistoryRound, SeatView } from "./tableModel";
import controls from "../styles/controls.module.css";
import styles from "./RoundHistory.module.css";

/**
 * The round history, in a modal dialog. It is open while it is rendered:
 * the owner renders it to open it, and stops on `onClose`, which comes from
 * the close button, Escape or a press on the backdrop.
 */
export function RoundHistory({
  seats,
  rounds,
  onClose,
}: {
  seats: readonly SeatView[];
  rounds: readonly HistoryRound[];
  onClose: () => void;
}) {
  const t = useTranslations("table.history");
  const titleId = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    const element = dialog.current;
    if (!element) return;
    if (!element.open) element.showModal();
    closeButton.current?.focus();
    return () => {
      if (element.open) element.close();
    };
  }, []);

  return (
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-labelledby={titleId}
      // Escape is handled here rather than left to the browser, so the
      // owner hears of it however the dialog is implemented.
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          onClose();
        }
      }}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => {
        // The dialog fills its content, so only the backdrop is the
        // dialog itself.
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div className={styles.content}>
        <header className={styles.header}>
          <h2 className={styles.title} id={titleId}>
            {t("title")}
          </h2>
          <button
            ref={closeButton}
            type="button"
            className={controls.quiet}
            onClick={onClose}
          >
            {t("close")}
          </button>
        </header>
        <div className={styles.body}>
          <RoundSheet seats={seats} rounds={rounds} />
        </div>
      </div>
    </dialog>
  );
}

/**
 * Every completed round: its facts, and each seat's bid, tricks won, result,
 * points and running total. The sheet is laid out by its own width: one row
 * to a round where the facts and four seats fit side by side, and the facts
 * on a line above the seats where they do not. Each form is drawn for the
 * eye alone; the words a screen reader hears are the same in both.
 */
export function RoundSheet({
  seats,
  rounds,
}: {
  seats: readonly SeatView[];
  rounds: readonly HistoryRound[];
}) {
  const t = useTranslations("table");
  const nameOf = (seat: Seat) =>
    seats.find((each) => each.seat === seat)?.name.name ?? "";

  if (rounds.length === 0) {
    return (
      <div className={styles.sheet}>
        <p className={styles.none}>{t("history.none")}</p>
      </div>
    );
  }

  return (
    <div className={styles.sheet}>
      <p className={styles.key} aria-hidden="true">
        {t("history.key")}
      </p>
      <div
        role="table"
        className={styles.table}
        aria-label={t("history.title")}
      >
        <div role="rowgroup" className={styles.head}>
          <div role="row" className={styles.row}>
            <span role="columnheader" className={styles.corner}>
              <span className={styles.hidden}>{t("history.title")}</span>
            </span>
            {seats.map((seat) => (
              <span key={seat.seat} role="columnheader" className={styles.seat}>
                <PlayerName seat={seat} />
              </span>
            ))}
          </div>
        </div>
        <div role="rowgroup">
          {rounds.map((round) => (
            <div key={round.number} role="row" className={styles.row}>
              <RoundFacts round={round} nameOf={nameOf} />
              {round.cells.map((cell) => (
                <Cell
                  key={cell.seat}
                  cell={cell}
                  chose={cell.seat === round.chooser}
                />
              ))}
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

function RoundFacts({
  round,
  nameOf,
}: {
  round: HistoryRound;
  nameOf: (seat: Seat) => string;
}) {
  const t = useTranslations("table");
  const suit = trumpSuit(round.trump);
  const chooser = nameOf(round.chooser);
  const dealer = nameOf(round.dealer);
  const cards = t("history.cards", { n: round.handSize });

  return (
    <div role="rowheader" className={styles.facts}>
      <span className={styles.wideFacts}>
        <span className={styles.round}>{t("round", { n: round.number })}</span>
        <span>{cards}</span>
        <span>{t("dealerIs", { name: dealer })}</span>
        <span>
          {t("history.trump", { trump: suit ?? "none", name: chooser })}
        </span>
      </span>
      <span className={styles.narrowFacts} aria-hidden="true">
        {[
          t("round", { n: round.number }),
          cards,
          t("history.trumpShort", {
            trump: suit === null ? t("noTrumpsShort") : suitSymbol(suit),
            name: chooser,
          }),
          t("history.dealer", { name: dealer }),
        ].join(" · ")}
      </span>
    </div>
  );
}

function Cell({ cell, chose }: { cell: HistoryCell; chose: boolean }) {
  const t = useTranslations("table");
  const mark = cell.made ? "✓" : "✗";
  const points = t("points", { n: cell.points });
  const bid = t("bid", { n: cell.bid });
  const won = t("won", { n: cell.won });

  return (
    <div role="cell" className={styles.cell} data-made={cell.made}>
      <span className={styles.hidden}>
        {[
          bid,
          won,
          cell.made ? t("madeBid") : t("missedBid"),
          points,
          t("history.total", { n: cell.total }),
        ].join(", ")}
      </span>
      <span className={styles.wideCell} aria-hidden="true">
        <span>
          {bid} · {won} <span className={styles.mark}>{mark}</span>
        </span>
        <span>
          {points}
          <span className={styles.total}>
            {t("history.total", { n: cell.total })}
          </span>
        </span>
      </span>
      <span className={styles.narrowCell} aria-hidden="true">
        <span>
          {cell.bid}/{cell.won} <span className={styles.mark}>{mark}</span>
        </span>
        <span>{points}</span>
        <span className={styles.total}>{cell.total}</span>
      </span>
      {chose && (
        <span
          className={styles.star}
          role="img"
          aria-label={t("history.chose")}
          title={t("history.chose")}
        >
          <span aria-hidden="true">★</span>
        </span>
      )}
    </div>
  );
}
