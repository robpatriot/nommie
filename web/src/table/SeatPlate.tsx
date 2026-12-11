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
      <span className={styles.facts}>
        {seat.bid !== null && <span>{t("bid", { n: seat.bid })}</span>}
        {seat.won !== null && (
          <span data-made={seat.result ? seat.result.made : undefined}>
            {t("won", { n: seat.won })}
            {seat.result && (
              <>
                {" "}
                <span className={styles.mark} aria-hidden="true">
                  {seat.result.made ? "✓" : "✗"}
                </span>
                <span className={styles.hidden}>
                  {seat.result.made ? t("madeBid") : t("missedBid")}
                </span>
              </>
            )}
          </span>
        )}
        {seat.result && <span>{t("points", { n: seat.result.points })}</span>}
      </span>
      {seat.wonTrick && <span className={styles.hidden}>{t("wonTrick")}</span>}
    </li>
  );
}
