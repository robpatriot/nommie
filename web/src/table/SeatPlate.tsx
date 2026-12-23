import type { CSSProperties } from "react";
import { useTranslations } from "use-intl";
import { PlayerName } from "./PlayerName";
import type { SeatView } from "./tableModel";
import styles from "./SeatPlate.module.css";
import nameStyles from "./PlayerName.module.css";

/** A seat at the table: who plays it, and how their round is going. */
export function SeatPlate({
  seat,
  style,
}: {
  seat: SeatView;
  style: CSSProperties;
}) {
  const t = useTranslations("table");

  return (
    <li
      className={styles.seat}
      style={style}
      aria-current={seat.toAct || undefined}
      data-won-trick={seat.wonTrick || undefined}
    >
      <span className={styles.who}>
        <PlayerName seat={seat} />
        {seat.dealer && (
          <abbr
            className={[nameStyles.marker, nameStyles.dealer].join(" ")}
            title={t("dealer")}
          >
            {t("dealerShort")}
          </abbr>
        )}
      </span>
      <Facts bid={seat.bid} won={seat.won} result={seat.result} />
      {seat.wonTrick && <span className={styles.hidden}>{t("wonTrick")}</span>}
    </li>
  );
}

/**
 * The bid and tricks won as one pill, won before bid, and at a round's end
 * its points. The pills are too narrow for words on every seat, so a screen
 * reader hears the words instead.
 */
function Facts({ bid, won, result }: Pick<SeatView, "bid" | "won" | "result">) {
  const t = useTranslations("table");
  // The line stays when empty: its height is part of where the name sits.
  if (bid === null) return <span className={styles.facts} />;

  const spoken = [t("bid", { n: bid })];
  if (won !== null) spoken.push(t("won", { n: won }));
  if (result) {
    spoken.push(
      result.made ? t("madeBid") : t("missedBid"),
      t("points", { n: result.points }),
    );
  }

  return (
    <>
      <span className={styles.hidden}>{spoken.join(", ")}</span>
      <span className={styles.facts}>
        {result ? (
          <>
            <span data-made={result.made} aria-hidden="true">
              {won}/{bid}{" "}
              <span className={styles.mark}>{result.made ? "✓" : "✗"}</span>
            </span>
            <span className={styles.points} aria-hidden="true">
              {t("points", { n: result.points })}
            </span>
          </>
        ) : (
          <span aria-hidden="true">
            {/* The space is inside the word, so that the figures alone have none. */}
            <span className={styles.word}>
              {won === null ? t("seatBid") : t("seatWon")}{" "}
            </span>
            {won === null ? (
              bid
            ) : (
              <>
                {won}/{bid}
              </>
            )}
          </span>
        )}
      </span>
    </>
  );
}
