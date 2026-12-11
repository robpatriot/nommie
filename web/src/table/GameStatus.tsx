import { useTranslations } from "use-intl";
import { trumpSuit } from "./cards";
import { suitSymbol } from "./PlayingCard";
import type { TableModel } from "./tableModel";
import styles from "./GameStatus.module.css";

/**
 * The head of the side card: whose turn it is, in the same words in every
 * phase, or while a completed trick is held, who won it or which round is
 * over. Then the round's facts in full. The trick area's pills repeat the
 * trump and the bids in short.
 */
export function GameStatus({ model }: { model: TableModel }) {
  const t = useTranslations("table");
  const dealer = model.seats.find((seat) => seat.dealer);

  return (
    <div className={styles.status}>
      <p className={styles.turn} role="status">
        <StatusLine model={model} />
      </p>
      <ul className={styles.facts}>
        <li>{t("round", { n: model.round })}</li>
        {dealer && <li>{t("dealerIs", { name: dealer.name.name })}</li>}
        <li>
          <TrumpFact model={model} />
        </li>
        <li>{t("bids", { bids: model.bidsMade, tricks: model.handSize })}</li>
      </ul>
    </div>
  );
}

function StatusLine({ model }: { model: TableModel }) {
  const t = useTranslations("table.status");
  if (model.held === "round") return t("roundOver", { n: model.round });
  if (model.held === "trick") {
    const winner = model.seats.find((seat) => seat.wonTrick);
    if (!winner) return null;
    return winner.viewer
      ? t("youWonTrick")
      : t("wonTrick", { name: winner.name.name });
  }
  const toAct = model.toAct;
  if (!toAct) return null;
  return toAct.viewer
    ? t("yourTurn", { action: model.phase })
    : t("waiting", { action: model.phase, name: toAct.name.name });
}

function TrumpFact({ model }: { model: TableModel }) {
  const t = useTranslations("table");
  if (model.trump === null) return t("trumpsUndecided");
  const suit = trumpSuit(model.trump);
  if (suit === null) return t("noTrumps");
  return (
    <>
      {t("trumps", { suit })} <span aria-hidden="true">{suitSymbol(suit)}</span>
    </>
  );
}
