import { useTranslations } from "use-intl";
import type { SeatView } from "./tableModel";
import styles from "./PlayerName.module.css";

/**
 * A seat's name, as shown everywhere: the viewer's with a "you" marker
 * beside it, an AI player's with a marker that it is one.
 */
export function PlayerName({
  seat,
}: {
  seat: Pick<SeatView, "name" | "viewer">;
}) {
  const t = useTranslations("table");

  return (
    <span className={styles.player}>
      <span className={styles.name}>{seat.name.name}</span>
      {seat.viewer && (
        <span className={[styles.marker, styles.you].join(" ")}>
          {t("you")}
        </span>
      )}
      {seat.name.ai && <span className={styles.marker}>{t("ai")}</span>}
    </span>
  );
}
