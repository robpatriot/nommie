import { useTranslations } from "use-intl";
import type { SeatView } from "./tableModel";
import styles from "./PlayerName.module.css";

/**
 * A seat's name, as shown everywhere: the viewer's with a "you" marker
 * beside it, an AI player's with a marker that it is one. A stand-in's name
 * says on hover whom it plays for; the line under its name says it to
 * everyone else (`AiLabel`). With `stacked`, the marker is centred under the
 * name, which leaves the name the whole width.
 */
export function PlayerName({
  seat,
  stacked = false,
}: {
  seat: Pick<SeatView, "name" | "viewer">;
  stacked?: boolean;
}) {
  const t = useTranslations("table");

  return (
    <span className={styles.player} data-stacked={stacked || undefined}>
      <span
        className={styles.name}
        title={
          seat.name.standsInFor === undefined
            ? undefined
            : t("standsIn", { name: seat.name.standsInFor })
        }
      >
        {seat.name.name}
      </span>
      {seat.viewer && (
        <span className={[styles.marker, styles.you].join(" ")}>
          {t("you")}
        </span>
      )}
      {seat.name.ai && <span className={styles.marker}>{t("ai")}</span>}
    </span>
  );
}
