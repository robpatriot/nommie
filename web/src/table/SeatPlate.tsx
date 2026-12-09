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
        {seat.won !== null && <span>{t("won", { n: seat.won })}</span>}
      </span>
    </li>
  );
}
