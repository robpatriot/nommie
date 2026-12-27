import type { ReactNode } from "react";
import { useTranslations } from "use-intl";
import { trumpSuit } from "./cards";
import { suitSymbol } from "./PlayingCard";
import type { TableModel } from "./tableModel";
import styles from "./GameStatus.module.css";

/**
 * The head of the side card: the game's number, with the trick's while
 * cards are played, over the phase and whose turn it is, or while a
 * completed trick is held, who won it, or while a round is held, that it is
 * over. Then the round's facts in full. The trick area's pills repeat the
 * trump and the bids in short.
 */
export function GameStatus({
  gameId,
  model,
}: {
  gameId: bigint;
  model: TableModel;
}) {
  const t = useTranslations("table.facts");
  const dealer = model.seats.find((seat) => seat.dealer);

  return (
    <div className={styles.status}>
      <div className={styles.head}>
        <p className={styles.kicker}>{t("game", { id: String(gameId) })}</p>
        {model.phase === "playing" && (
          <dl className={styles.trick}>
            <dt className={styles.label}>{t("trick")}</dt>
            <dd className={styles.figure}>
              {t("trickValue", { n: model.trick.number, of: model.handSize })}
            </dd>
          </dl>
        )}
      </div>
      <Turn model={model} />
      <dl className={styles.facts}>
        <Fact label={t("round")}>{model.round}</Fact>
        {dealer && <Fact label={t("dealer")}>{dealer.name.name}</Fact>}
        <Fact label={t("trumps")}>
          <TrumpFact model={model} />
        </Fact>
        <Fact label={t("bids")}>
          {t("bidsValue", { bids: model.bidsMade, tricks: model.handSize })}
        </Fact>
      </dl>
    </div>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className={styles.label}>{label}</dt>
      <dd className={styles.value}>{children}</dd>
    </div>
  );
}

/**
 * The phase as a heading over whose turn it is, or who won the held trick,
 * with that player in the accent colour. A held round's end is the heading
 * alone. It is not announced as it changes: `MoveAnnouncer` says whose turn
 * it is, after the moves that led to it. The space between the lines keeps
 * their words apart in its text.
 */
function Turn({ model }: { model: TableModel }) {
  const t = useTranslations("table.status");
  const who = (chunks: ReactNode) => (
    <span className={styles.who}>{chunks}</span>
  );

  let heading: ReactNode = t("phase", { phase: model.phase });
  let line: ReactNode = null;
  if (model.held === "round") {
    heading = t("roundOver", { n: model.round });
  } else if (model.held === "trick") {
    const winner = model.seats.find((seat) => seat.wonTrick);
    if (winner) {
      line = winner.viewer
        ? t.rich("youWonTrick", { who })
        : t.rich("wonTrick", { who, name: winner.name.name });
    }
  } else if (model.toAct) {
    line = model.toAct.viewer
      ? t.rich("yourTurn", { who })
      : t.rich("turn", { who, name: model.toAct.name.name });
  }

  return (
    <div className={styles.turn} role="group" aria-label={t("label")}>
      <p className={styles.heading}>{heading}</p>
      {line && (
        <>
          {" "}
          <p className={styles.line}>{line}</p>
        </>
      )}
    </div>
  );
}

function TrumpFact({ model }: { model: TableModel }) {
  const t = useTranslations("table");
  if (model.trump === null) return t("facts.trumpsUndecided");
  const suit = trumpSuit(model.trump);
  if (suit === null) return t("noTrumps");
  return (
    <>
      {t("suit", { suit })} <span aria-hidden="true">{suitSymbol(suit)}</span>
    </>
  );
}
